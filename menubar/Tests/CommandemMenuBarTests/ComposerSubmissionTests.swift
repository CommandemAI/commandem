import XCTest
@testable import CommandemMenuBar

final class ComposerSubmissionTests: XCTestCase {
    func testRoutingInFlightDoesNotSwallowTextOrAttachments() {
        XCTAssertTrue(ComposerSubmissionPolicy.canSubmit(
            trimmedText: "second turn", imageCount: 0, tierRoutingPending: true))
        XCTAssertTrue(ComposerSubmissionPolicy.canSubmit(
            trimmedText: "", imageCount: 1, tierRoutingPending: true))
    }

    func testEmptyComposerStillDoesNothing() {
        XCTAssertFalse(ComposerSubmissionPolicy.canSubmit(
            trimmedText: "", imageCount: 0, tierRoutingPending: false))
        XCTAssertFalse(ComposerSubmissionPolicy.canSubmit(
            trimmedText: "", imageCount: 0, tierRoutingPending: true))
    }
}
