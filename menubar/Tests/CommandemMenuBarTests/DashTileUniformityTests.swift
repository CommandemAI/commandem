import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Mission m-8ec4342f: one tile, one grid, one action card. These are source
/// and pure-function checks: they fail on the three-wrapper layout that
/// preceded the shared system and need no render.
final class DashTileUniformityTests: XCTestCase {
    private var source: URL {
        URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar")
    }
    private func read(_ name: String) throws -> String {
        try String(contentsOf: source.appendingPathComponent(name), encoding: .utf8)
    }

    func testPlanTilesDoNotScrollSideways() throws {
        let strip = try read("PlanDashboardStrip.swift")
        XCTAssertFalse(strip.contains("ScrollView(.horizontal"), "Plan's tile row must wrap, never scroll sideways")
        XCTAssertFalse(strip.contains("PlanDashTileView"), "Plan uses the shared DashTile")
        XCTAssertFalse(strip.contains("ViewThatFits"), "no fit-or-scroll fallback in the Plan strip")
    }

    func testOnlyDashTileWrapsTheTileCardInAButton() throws {
        let files = try FileManager.default.contentsOfDirectory(at: source, includingPropertiesForKeys: nil)
            .filter { $0.pathExtension == "swift" }
        XCTAssertGreaterThan(files.count, 100, "Source-root admission failed")
        var holders: [String] = []
        for f in files {
            let text = try String(contentsOf: f, encoding: .utf8)
            // A dashboard file declaring its own tile width.
            if f.lastPathComponent.hasPrefix("PlanDashboard") || f.lastPathComponent.hasPrefix("ReviewDashboard")
                || f.lastPathComponent.hasPrefix("BridgeDashboard") {
                XCTAssertFalse(text.contains("tileWidth"), "\(f.lastPathComponent) declares its own tile width")
            }
            if text.contains("struct DashTileButton") || text.contains("struct PlanDashTileView") {
                holders.append(f.lastPathComponent)
            }
        }
        XCTAssertEqual(holders, [], "the old tile wrappers are gone: \(holders)")
        let parts = try read("DashboardParts.swift")
        XCTAssertEqual(parts.components(separatedBy: "OverviewTileCard(").count - 1, 1,
                       "exactly one place draws the tile card for dashboards")
    }

    func testGridAlwaysWrapsAtNarrowWidths() {
        typealias G = DashTileGrid<EmptyView>
        XCTAssertEqual(G.columnCount(width: 100, count: 8), 1, "narrower than a tile still shows one column")
        XCTAssertEqual(G.columnCount(width: 340, count: 8), 2)
        XCTAssertEqual(G.columnCount(width: 520, count: 8), 3)
        XCTAssertEqual(G.columnCount(width: 1600, count: 8), 8, "never more columns than tiles")
        XCTAssertEqual(G.columnCount(width: 520, count: 0), 0)
        // A row of N tiles needs N columns; any narrower pane wraps to more rows.
        let rows = (8 + G.columnCount(width: 520, count: 8) - 1) / G.columnCount(width: 520, count: 8)
        XCTAssertGreaterThan(rows, 1)
    }

    func testIdentifiersAreKept() {
        let t = OverviewTile(id: "failed", label: "Failed", value: "1", detail: nil, systemImage: "x")
        XCTAssertEqual(DashTile<EmptyView>.identifier(for: t, role: .display), "dashboard.tile.failed")
        XCTAssertEqual(DashTile<EmptyView>.identifier(for: t, role: .filter(selected: false, action: {})),
                       "dashboard.tile.failed")
        XCTAssertEqual(DashTile<EmptyView>.identifier(for: t, role: .route(.usage, open: { _ in })),
                       "combined.overview.tile.failed")
        XCTAssertEqual(DashTile<EmptyView>.identifier(for: t, role: .display, prefix: "plan.dashboard.tile."),
                       "plan.dashboard.tile.failed")
    }

    func testCardsAreCappedAtSixEverywhere() {
        XCTAssertEqual(BridgeDashboard.cardCap, 6)
        XCTAssertEqual(ReviewDashboard.cardCap, 6)
        XCTAssertEqual(PlanDashboard.cardCap, 6)
        XCTAssertEqual(FleetOverview.cardCap, 6)
        let nodes = (1...9).map { FleetAreaNode(name: "n\($0)", kind: nil, reachable: true, runs: 1, error: nil) }
            + [FleetAreaNode(name: "idle", kind: nil, reachable: true, runs: 0, error: nil)]
        let shown = FleetOverview.cardNodes(nodes)
        XCTAssertEqual(shown.cards.count, 6)
        XCTAssertEqual(shown.hidden, 3)
        XCTAssertEqual(shown.quiet, 1)
    }

    func testShowAllIsOfferedOnlyPastTheCap() throws {
        let review = try read("ReviewDashboardView.swift")
        XCTAssertTrue(review.contains("DashShowAllButton"), "Review caps its cards and offers Show all")
        XCTAssertFalse(review.contains("continue in the list below"), "the old inert note is gone")
    }

    func testFleetTilesNeverDrawUnknownAsZero() {
        let up = FleetAreaNode(name: "a", kind: nil, reachable: true, runs: 2, error: nil)
        let down = FleetAreaNode(name: "b", kind: nil, reachable: false, runs: 0, error: "token expired")
        let loading = FleetOverview.tiles(nodes: [], squadrons: [], read: .loading)
        XCTAssertEqual(loading.map(\.value), ["...", "...", "...", "..."])
        let failed = FleetOverview.tiles(nodes: [], squadrons: [], read: .failed)
        XCTAssertEqual(failed.map(\.value), ["Unknown", "Unknown", "Unknown", "Unknown"])
        let loaded = FleetOverview.tiles(nodes: [up, down], squadrons: [], read: .loaded)
        XCTAssertEqual(loaded.map(\.value), ["1", "1", "2", "0"])
        XCTAssertEqual(loaded[1].tone, .failed)
        XCTAssertTrue(loaded[3].unknown, "zero squadrons draws quiet")
    }

    func testDashboardBodiesRunNoSubprocessOrFileIO() throws {
        for name in ["DashboardParts.swift", "PlanDashboardStrip.swift", "ReviewDashboardView.swift",
                     "BridgeDashboardView.swift", "FleetOverviewTiles.swift"] {
            let text = try read(name)
            for banned in ["Process(", "CommandemExec", "FileManager", "contentsOfFile", "contentsOf:", "UserDefaults"] {
                XCTAssertFalse(text.contains(banned), "\(name) must not use \(banned) in a render path")
            }
        }
    }
}
