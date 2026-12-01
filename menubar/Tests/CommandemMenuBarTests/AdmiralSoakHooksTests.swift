import Foundation
import XCTest
@testable import CommandemMenuBar

/// The harness hooks for the Admiral coupling study (Mission m-e1c2f028).
/// Pure env parsing, the planted-stall control and the per-pane counts. Nothing
/// here launches a window or activates the app.
final class AdmiralSoakHooksTests: XCTestCase {
    private func parse(_ extra: [String: String], soak: Bool = true) -> AdmiralSoak.Config {
        var env = extra
        if soak { env["COMMANDEM_SOAK"] = "1" }
        return AdmiralSoak.Config.parse(env)
    }

    func testEnvParsingSelectsTheRightArm() {
        let closed = parse(["COMMANDEM_SOAK_ADMIRAL": "closed"])
        XCTAssertEqual(closed.arm, .closed)
        XCTAssertFalse(closed.arm!.panelOpen); XCTAssertFalse(closed.arm!.streams)

        let open = parse(["COMMANDEM_SOAK_ADMIRAL": "open"])
        XCTAssertEqual(open.arm, .open)
        XCTAssertTrue(open.arm!.panelOpen); XCTAssertFalse(open.arm!.streams)

        let stream = parse(["COMMANDEM_SOAK_ADMIRAL": "stream"])
        XCTAssertEqual(stream.arm, .stream)
        XCTAssertTrue(stream.arm!.panelOpen); XCTAssertTrue(stream.arm!.streams)
        XCTAssertFalse(stream.arm!.fastPollers)

        let fast = parse(["COMMANDEM_SOAK_ADMIRAL": "stream-fast"])
        XCTAssertEqual(fast.arm, .streamFast)
        XCTAssertTrue(fast.arm!.streams); XCTAssertTrue(fast.arm!.fastPollers)
        XCTAssertTrue(closed.errors.isEmpty && fast.errors.isEmpty)
    }

    func testEnvParsingScreenAndStall() {
        for (raw, screen) in [("bridge", AdmiralSoak.Screen.bridge), ("plan", .plan), ("chat", .chat)] {
            XCTAssertEqual(parse(["COMMANDEM_SOAK_SCREEN": raw]).screen, screen)
        }
        XCTAssertEqual(parse(["COMMANDEM_SOAK_PLANT_STALL_MS": "200"]).plantStallMS, 200)
        XCTAssertEqual(AdmiralSoak.Screen.bridge.pane, "bridge")
        XCTAssertEqual(AdmiralSoak.Screen.plan.pane, "plan")
    }

    func testBadValuesAreReportedNotGuessed() {
        let bad = parse(["COMMANDEM_SOAK_ADMIRAL": "idle", "COMMANDEM_SOAK_SCREEN": "home",
                         "COMMANDEM_SOAK_PLANT_STALL_MS": "-5"])
        XCTAssertNil(bad.arm); XCTAssertNil(bad.screen); XCTAssertNil(bad.plantStallMS)
        XCTAssertEqual(bad.errors.count, 3)
        XCTAssertFalse(bad.active, "a bad value must not select an arm")
    }

    func testHooksAreInertOutsideTheSoakHarness() {
        let cfg = parse(["COMMANDEM_SOAK_ADMIRAL": "stream-fast", "COMMANDEM_SOAK_SCREEN": "plan",
                         "COMMANDEM_SOAK_PLANT_STALL_MS": "200"], soak: false)
        XCTAssertFalse(cfg.active)
        XCTAssertNil(cfg.arm); XCTAssertNil(cfg.screen); XCTAssertNil(cfg.plantStallMS)
    }

    #if DEBUG
    /// The planted control: a 200 ms main-thread block, synchronous on main,
    /// logged as a STALL carrying the pane of the view that entered it.
    /// Needs COMMANDEM_STALL_THRESHOLD_SECONDS=0.15 (the default 1 s hides it).
    @MainActor
    func testPlantedStallIsLoggedAndTaggedToTheShownPane() async throws {
        try XCTSkipUnless(RenderWatch.enabled)
        try XCTSkipUnless(RenderWatch.stallThresholdForTesting > 0 && RenderWatch.stallThresholdForTesting <= 0.15,
                          "run with COMMANDEM_STALL_THRESHOLD_SECONDS=0.15")
        let pane = "plant-\(UUID().uuidString.prefix(8))"
        PlantedStall.register(RenderWatch.Context(window: "main-plant", pane: pane))
        RenderWatch.start()
        PlantedStall.arm(ms: 200, everyTicks: 1, pane: pane)
        defer { PlantedStall.disarm() }
        let log = RenderWatch.stormLogURLForTesting
        var found: String?
        for _ in 0..<120 where found == nil {
            try await Task.sleep(nanoseconds: 100_000_000)
            let text = (try? String(contentsOf: log, encoding: .utf8)) ?? ""
            found = text.split(separator: "\n").map(String.init).last {
                $0.contains("STALL main busy") && $0.contains("pane=\(pane) ")
            }
        }
        let line = try XCTUnwrap(found, "no STALL line tagged pane=\(pane) within 12 s")
        XCTAssertTrue(line.contains("window=main-plant"), line)
        XCTAssertGreaterThan(PlantedStall.firedCount, 0)
    }

    /// An unregistered pane must not fire at all: no stall is better than a mistagged one.
    @MainActor
    func testPlantedStallWithoutAShownPaneDoesNotFire() {
        PlantedStall.disarm()
        PlantedStall.arm(ms: 200, everyTicks: 1, pane: "never-registered-\(UUID())")
        defer { PlantedStall.disarm() }
        PlantedStall.sampleTick()
        XCTAssertEqual(PlantedStall.firedCount, 0)
        XCTAssertEqual(PlantedStall.skippedNoPane, 1)
    }
    #endif

    func testLifetimeCountsAreKeptPerHostingPane() throws {
        try XCTSkipUnless(RenderWatch.enabled)
        let view = "PaneProbe-\(UUID())"
        let paneA = "paneA-\(UUID())", paneB = "paneB-\(UUID())"
        for _ in 0..<3 { RenderWatch.tick(view, context: .init(window: "w", pane: paneA)) }
        RenderWatch.tick(view, context: .init(window: "w", pane: paneB))
        let by = RenderWatch.cumulativePaneSnapshot()
        XCTAssertEqual(by[paneA]?[view], 3)
        XCTAssertEqual(by[paneB]?[view], 1)
        XCTAssertEqual(RenderWatch.cumulativeSnapshot()[view], 4, "countsByView still sums panes")
    }

    func testCountsJSONGainsPerPaneCountsAdditively() async throws {
        try XCTSkipUnless(RenderWatch.enabled)
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: root) }
        let environment = ["COMMANDEM_SUPPORT_DIR": root.path,
                           "COMMANDEM_HOME": root.appendingPathComponent("ignored").path,
                           "COMMANDEM_SOAK": "1"]
        let view = "PaneExport-\(UUID())", pane = "exportPane-\(UUID())"
        RenderWatch.tick(view, context: .init(window: "w", pane: pane))
        RenderWatch.tick(view, context: .init(window: "w", pane: pane))
        try await Task.detached { try RenderWatch.exportCumulativeCounts(environment: environment) }.value
        let data = try Data(contentsOf: root.appendingPathComponent("diagnostics/renderwatch-counts.json"))
        struct Snapshot: Decodable {
            let schema: Int
            let counts: [String: Int]
            let countsByPane: [String: Int]
            let countsByPaneView: [String: [String: Int]]
        }
        let snap = try JSONDecoder().decode(Snapshot.self, from: data)
        XCTAssertEqual(snap.schema, 1, "additive: the schema number does not move")
        XCTAssertEqual(snap.counts[view], 2, "countsByView keeps its meaning")
        XCTAssertEqual(snap.countsByPane[pane], 2)
        XCTAssertEqual(snap.countsByPaneView[pane]?[view], 2)
    }
}
