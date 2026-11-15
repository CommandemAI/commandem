import Foundation
import XCTest
@testable import CommandemMenuBar

/// The visible label must name the pane the existing action actually opens.
@MainActor
final class OverviewDestinationLabelReceivingTests: XCTestCase {
    func testKnownChecksLinkNamesTheCurrentDestinationWithoutChangingItsRoute() {
        let sources: [OverviewSource<[OverviewCheck]>] = [
            .ok([]), .ok([OverviewCheck(name: "fixture-check", ok: true)]),
            .ok([OverviewCheck(name: "fixture-check", ok: false)])
        ]
        for source in sources {
            let tile = OverviewTiles.checks(source)
            XCTAssertEqual(tile.destination, .monitor)
            XCTAssertEqual(tile.destinationLabel, WorkPane.monitor.title,
                "CHECKS_DESTINATION_LABEL_STALE actual=\(tile.destinationLabel ?? "nil") destination=\(WorkPane.monitor.title)")
            XCTAssertEqual(tile.destination?.windowCommand, "monitor:projects")
        }
    }

    func testUnavailableChecksKeepTheirReasonAndDoNotInventANavigationTarget() {
        let tile = OverviewTiles.checks(.unavailable("Owned fixture has no saved check result"))
        XCTAssertEqual(tile.value, "Unknown")
        XCTAssertTrue(tile.unknown)
        XCTAssertEqual(tile.detail, "Owned fixture has no saved check result")
        XCTAssertNil(tile.destination)
        XCTAssertNil(tile.destinationLabel)
    }
    func testHealthChipNamesTheCurrentDestinationForEverySavedStatus() throws {
        func snapshot(_ status: String?) throws -> ProjectDashboardSnapshot {
            let monitor: Any
            if let status { monitor = ["url": "https://example.test", "status": status] }
            else { monitor = NSNull() }
            let empty: [String: Any] = ["status": "available", "reason": "", "rows": [], "has_more": false]
            let body: [String: Any] = [
                "schema_version": 1, "project": ["name": "Owned health label fixture", "working_dir": "/synthetic/overview-health"],
                "observed_at": "2026-11-15T00:00:00Z", "tracker": empty, "missions": empty,
                "news": empty, "needs_you": empty, "usage": empty,
                "account_slots": ["status": "available", "reason": ""],
                "health": ["status": "available", "reason": "", "project": ["monitor": monitor, "last_action": "", "workbench_count": 3]],
                "limits": [], "sources": [:]
            ]
            return try JSONDecoder().decode(ProjectDashboardSnapshot.self,
                from: JSONSerialization.data(withJSONObject: body))
        }
        // Current product vocabulary is tested as data, not copied from the
        // status branch under test. Both routed titles use the existing source.
        XCTAssertEqual(WorkPane.monitor.title, ProductWorkspace.monitor.title)
        XCTAssertEqual(WorkPane.monitor.title, "All signals")
        let cases: [(String?, String, HomeTone, String)] = [
            ("up", "All signals: URL up", .good, "checkmark.circle.fill"),
            ("ok", "All signals: URL up", .good, "checkmark.circle.fill"),
            ("down", "All signals: URL down", .failed, "xmark.octagon.fill"),
            ("degraded", "All signals: URL degraded", .neutral, "questionmark.circle"),
            (nil, "All signals: no saved result", .neutral, "questionmark.circle"),
        ]
        for (status, expected, tone, image) in cases {
            let source = try snapshot(status)
            let chips = ProjectOverviewModel.chips(snap: source)
            XCTAssertEqual(chips.map(\.id), ["monitor", "workbenches"])
            let chip = try XCTUnwrap(chips.first { $0.id == "monitor" })
            XCTAssertEqual(chip.label, expected, "HEALTH_DESTINATION_LABEL_STALE status=\(status ?? "no-saved")")
            XCTAssertEqual(chip.tone, tone); XCTAssertEqual(chip.systemImage, image)
            XCTAssertEqual(chip.destination, .monitor)
            XCTAssertEqual(chip.destination?.windowCommand, "monitor:projects")
            XCTAssertEqual(source.health.project?.monitor?.status, status)
            if status != nil { XCTAssertEqual(source.health.project?.monitor?.url, "https://example.test") }
            XCTAssertEqual(chips.last?.label, "3 workbenches")
        }
    }
}
