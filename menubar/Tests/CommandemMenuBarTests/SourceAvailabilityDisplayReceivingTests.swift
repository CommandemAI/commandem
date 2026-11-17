import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class SourceAvailabilityDisplayReceivingTests: XCTestCase {
    func testAvailabilityCaptionsNameProjectStatusWhileWireIdentityStaysPolaris() {
        XCTAssertEqual(SourceAvailabilitySource.polaris.rawValue, "polaris")
        XCTAssertNil(ProjectSourceAvailability.notReported.caption)
        for reason in SourceAvailabilityReason.allCases {
            XCTAssertEqual(ProjectSourceAvailability.incomplete(reason).caption,
                "Project status source incomplete (\(reason.caption))")
        }
        XCTAssertEqual(ProjectSourceAvailability.invalid.caption, "Project status availability unreadable")
    }
    func testActualProjectFeedIssueCaptionsUseTheSameDisplayName() {
        for reason in SourceAvailabilityReason.allCases {
            XCTAssertEqual(CommandemModel.ProjectFeedIssue.sourceIncomplete(reason).caption,
                "Project status source incomplete (\(reason.caption))")
        }
        XCTAssertEqual(CommandemModel.ProjectFeedIssue.sourceAvailabilityUnreadable.caption,
            "Project status availability unreadable")
    }
    func testAllCurrentCaptionProducersKeepWireRawValuesOutOfDisplayedCopy() throws {
        let repo = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        for name in ["ProjectSourceAvailability.swift", "CommandemModel.swift", "CommandemStream.swift"] {
            let source = try String(contentsOf: repo.appendingPathComponent("menubar/Sources/CommandemMenuBar/"+name), encoding: .utf8)
            XCTAssertFalse(source.contains("SourceAvailabilitySource.polaris.rawValue"),
                "User-facing caption producer must use the display name, preserving the raw value only on the wire: \(name)")
        }
    }
}
