import Foundation
import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

final class ProjectOverviewMissionCountsTests: XCTestCase {
    private func inputs(_ counts: String?, legacy: OverviewSource<OverviewMissionCounts> = .unavailable("The roadmap is still loading")) throws -> ProjectOverviewInputs {
        let field = counts.map { ",\"mission_counts\":\($0)" } ?? ""
        let json = """
        {"schema_version":1,"project":{"name":"Fixture","working_dir":"/fixture"},"observed_at":"2026-11-07T12:00:00Z",
        "tracker":{"status":"available","reason":"","rows":[],"has_more":false},
        "account_slots":{"status":"unavailable","reason":"","used":null,"limit":null},
        "missions":{"status":"available","reason":"","rows":[],"has_more":true},
        "news":{"status":"available","reason":"","rows":[],"has_more":false},
        "needs_you":{"status":"available","reason":"","rows":[],"has_more":false},
        "health":{"status":"available","reason":"","project":null},
        "usage":{"status":"unavailable","reason":"","rows":[],"has_more":false},"limits":[],"sources":{}\(field)}
        """
        let snapshot = try ProjectDashboardSnapshot.decode(Data(json.utf8), expectedProject: "Fixture")
        let inputs = ProjectOverviewInputs(project: "Fixture", dashboard: .ok(snapshot), receipts: .ok([]), missionCounts: legacy,
            tokens: .unavailable("not read"), commitDates: .ok([]), checks: .ok([]))
        return inputs
    }
    private func tile(_ counts: String?, legacy: OverviewSource<OverviewMissionCounts> = .unavailable("The roadmap is still loading")) throws -> OverviewTile {
        try XCTUnwrap(ProjectOverviewModel.make(inputs(counts, legacy: legacy), now: Date()).tiles.first { $0.id == "missions" })
    }
    @MainActor func testFirstOpenTileRenderUsesDashboardCounts() throws {
        let model = ProjectOverviewModel.make(try inputs(#"{"status":"available","reason":"","done":3,"now":1,"next":1,"later":0}"#), now: Date())
        let view = NSHostingView(rootView: ProjectOverviewContent(model: model, width: 720).padding(16).frame(width: 720, height: 900, alignment: .topLeading).background(Color(nsColor: .windowBackgroundColor)).preferredColorScheme(.dark))
        view.frame = NSRect(x: 0, y: 0, width: 720, height: 900)
        let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 720, height: 900), styleMask: [.borderless], backing: .buffered, defer: false)
        window.contentView = view
        defer { window.orderOut(nil); window.contentView = nil }
        window.initialFirstResponder = nil
        window.setIsVisible(true)
        window.makeFirstResponder(nil)
        RunLoop.current.run(until: Date().addingTimeInterval(0.8))
        view.layoutSubtreeIfNeeded()
        let bitmap = try XCTUnwrap(view.bitmapImageRepForCachingDisplay(in: view.bounds))
        view.cacheDisplay(in: view.bounds, to: bitmap)
        let png = try XCTUnwrap(bitmap.representation(using: .png, properties: [:]))
        XCTAssertGreaterThan(png.count, 4000, "flat or missing fixture render")
        if let root = ProcessInfo.processInfo.environment["COMMANDEM_POST_TALK_RENDER_DIR"] {
            let dir = URL(fileURLWithPath: root); try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
            try png.write(to: dir.appendingPathComponent("unit2-first-open-overview-v3.png"))
        }
    }
    func testFirstOverviewUsesItsCompleteCountsWithoutPlanLoad() throws {
        let t = try tile(#"{"status":"available","reason":"","done":3,"now":1,"next":1,"later":0}"#)
        XCTAssertEqual(t.value, "3 of 5")
        XCTAssertFalse(t.unknown)
    }
    func testUnavailableCountsCannotBorrowOldPlanSuccess() throws {
        let t = try tile(#"{"status":"stale","reason":"Manifest unreadable","done":3,"now":1,"next":1,"later":0}"#,
            legacy: .ok(.init(done: 9, now: 0, next: 0, later: 0)))
        XCTAssertEqual(t.value, "Unknown")
        XCTAssertTrue(t.detail?.contains("Manifest unreadable") == true)
    }
    func testLegacyProducerKeepsMeasuredRoadmapFallback() throws {
        XCTAssertEqual(try tile(nil, legacy: .ok(.init(done: 1, now: 1, next: 0, later: 0))).value, "1 of 2")
        XCTAssertEqual(try tile(nil).value, "Unknown")
    }
    func testNegativeCountsNeverPaintAsMeasured() throws {
        XCTAssertEqual(try tile(#"{"status":"available","reason":"","done":-1,"now":1,"next":1,"later":0}"#).value, "Unknown")
    }
}
