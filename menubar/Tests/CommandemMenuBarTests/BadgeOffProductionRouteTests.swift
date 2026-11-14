import Foundation
import XCTest

/// Secondary route guard: runtime row/native receivers own the paint verdict.
/// This prevents a preview-only form or colour-level override from masquerading
/// as the production sidebar/tab input path.
final class BadgeOffProductionRouteTests: XCTestCase {
    private var sources: URL {
        URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().appendingPathComponent("Sources/CommandemMenuBar")
    }
    private func read(_ name: String) throws -> String {
        try String(contentsOf: sources.appendingPathComponent(name), encoding: .utf8)
    }
    func testActualSidebarBadgeLeafConsumesTheExistingStoredColourLevel() throws {
        let badge = try read("IconStatusBadge.swift")
        XCTAssertTrue(badge.contains("@AppStorage(TranscriptLookPrefs.colourKey)"),
            "The production badge leaf must follow the existing app colour preference, not a snapshot-only paint override")
        XCTAssertTrue(badge.contains("ChatColourLevel(rawValue:"), "Stored Off must remain Off")
        XCTAssertGreaterThanOrEqual(badge.components(separatedBy: "IconStatusBadgeAppearance.form(state:").count - 1, 2,
            "The actual native and SwiftUI paint paths must use the one form decision")
    }
    func testProjectProducersCarryExistingBucketStateIntoBothSidebarDensities() throws {
        let source = try read("CommandemWindow.swift")
        XCTAssertTrue(source.contains("IconStatusBadgeState.project(attention:"))
        XCTAssertGreaterThanOrEqual(source.components(separatedBy: "statusBadgeState: statusBadgeState(p)").count - 1, 3,
            "Compact, selectable and ordinary rows need the same source-owned projection")
        XCTAssertFalse(source.contains("@AppStorage(TranscriptLookPrefs.colourKey)"),
            "Do not move the colour preference subscription into the large window root")
    }
    func testNativeProducerCarriesTheExactTabGateInputWithoutInferringItFromMessages() throws {
        let window = try read("CommandemWindow.swift")
        XCTAssertTrue(window.contains("needsYou: chatTabNeedsYou"), "Actual tab factory must receive its gate input")
        guard let start = window.range(of: "private func chatTabNeedsYou(") else {
            return XCTFail("Actual per-tab needs-you producer is missing")
        }
        let helper = String(window[start.lowerBound...].prefix(1800))
        XCTAssertTrue(helper.contains("existingChat(project: project.name, key: chatNamespace(id)"))
        XCTAssertTrue(helper.contains("pendingConfirm"))
        XCTAssertTrue(helper.contains("pendingPlan"))
        XCTAssertFalse(helper.contains("messages.last"))
    }
}
