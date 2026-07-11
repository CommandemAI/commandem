import XCTest
@testable import CommandemMenuBar

final class FoundationModelSupportTests: XCTestCase {

    // Detection must NEVER crash and must return SOME status on any machine,
    // regardless of OS version / SDK / Apple-Intelligence state. (The whole
    // point of the layered guards.)
    func testStatusNeverCrashesAndHasReason() {
        let status = FoundationModelSupport.status()
        XCTAssertFalse(status.reason.isEmpty, "every status must carry a user-facing reason")
        // isAvailable is the single gate and must agree with the enum.
        XCTAssertEqual(FoundationModelSupport.isAvailable, status == .available)
    }

    // Repeated calls are consistent (the framework caches; our branches are pure).
    func testStatusIsStable() {
        XCTAssertEqual(FoundationModelSupport.status(), FoundationModelSupport.status())
    }

    // Every case maps to a non-empty, distinct-enough reason string.
    func testReasonsArePresent() {
        let cases: [FoundationModelStatus] = [
            .available, .unsupportedOS, .frameworkUnavailable,
            .deviceNotEligible, .notEnabled, .modelNotReady, .unknown("x"),
        ]
        for c in cases {
            XCTAssertFalse(c.reason.isEmpty, "\(c) should have a reason")
        }
        XCTAssertTrue(FoundationModelStatus.available.isAvailable)
        XCTAssertFalse(FoundationModelStatus.notEnabled.isAvailable)
    }
}
