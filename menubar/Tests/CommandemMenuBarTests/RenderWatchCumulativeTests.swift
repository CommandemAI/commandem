import Foundation
import XCTest
@testable import CommandemMenuBar

final class RenderWatchCumulativeTests: XCTestCase {
    func testLifetimeCountsSurviveSamplerDrains() throws {
        try XCTSkipUnless(RenderWatch.enabled)
        let view = "CumulativeProbe-\(UUID())"
        for _ in 0..<3 { RenderWatch.tick(view) }
        XCTAssertEqual(RenderWatch.drainSampleCounts()[view], 3)
        XCTAssertNil(RenderWatch.drainSampleCounts()[view])
        XCTAssertEqual(RenderWatch.cumulativeSnapshot()[view], 3)

        for _ in 0..<2 { RenderWatch.tick(view) }
        XCTAssertEqual(RenderWatch.drainSampleCounts()[view], 2)
        XCTAssertNil(RenderWatch.drainSampleCounts()[view])
        // Planted red: clearing cumulative in drainSampleCounts makes this nil.
        XCTAssertEqual(RenderWatch.cumulativeSnapshot()[view], 5)
    }

    func testExportReplacesSnapshotUnderSupportOverride() async throws {
        try XCTSkipUnless(RenderWatch.enabled)
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: root) }
        let environment = ["COMMANDEM_SUPPORT_DIR": root.path,
                           "COMMANDEM_HOME": root.appendingPathComponent("ignored").path,
                           "COMMANDEM_SOAK": "1"]
        let file = root.appendingPathComponent("diagnostics/renderwatch-counts.json")
        let view = "ExportProbe-\(UUID())"
        struct Snapshot: Decodable {
            let schema: Int
            let since: String
            let counts: [String: Int]
        }

        RenderWatch.tick(view)
        try await Task.detached { try RenderWatch.exportCumulativeCounts(environment: environment) }.value
        let first = try JSONDecoder().decode(Snapshot.self, from: Data(contentsOf: file))
        XCTAssertEqual(first.schema, 1)
        XCTAssertEqual(first.counts[view], 1)
        let start = try XCTUnwrap(RelaunchReceipt.currentProcessStart())
        XCTAssertEqual(first.since, ISO8601DateFormatter().string(from: start))

        RenderWatch.tick(view)
        try await Task.detached { try RenderWatch.exportCumulativeCounts(environment: environment) }.value
        let second = try JSONDecoder().decode(Snapshot.self, from: Data(contentsOf: file))
        XCTAssertEqual(second.schema, 1)
        XCTAssertEqual(second.since, first.since)
        XCTAssertEqual(second.counts[view], 2)
    }

    func testWindowSuffixOnWatchdogLineFormats() throws {
        try XCTSkipUnless(RenderWatch.enabled)
        let logged = [
            "STORM View re-rendered 150x in 1s (2s sustained)",
            "STALL main thread busy 1.1s in pane 'detail:Chat' -- evaluating stack capture request",
            "STALL stack capture requested",
            "STALL main busy 1.1s pane=detail:Chat views=none",
            "HANG main thread unresponsive for 5.2s in pane 'detail:Chat' (busiest views this window: View)",
            "HANG stack capture requested",
            "main thread recovered after 6.0s",
            "restart WITHHELD at 120s: host saturated",
            "restart DEFERRED at 30s: episode had load pressure",
            "RECOVER main wedged 30s in pane 'detail:Chat' -- auto-restarting the app",
        ]
        let persisted = [
            "STORM View 150/s (2s)",
            "STALL onset 1.10s pane=detail:Chat sample=requested phases=[]",
            "STALL detected 1.1s ax=0/s pane=detail:Chat views=none graphs=[]",
            "STALL capture deferred: another diagnostic request is still active",
            "STALL main busy 1.1s pane=detail:Chat views=none load=0.5",
            "HANG main unresponsive 5.2s ax=0/s pane=detail:Chat views=none graphs=[]",
            "HANG capture deferred: another diagnostic request is still active",
            "HANG restart withheld 120s pane=detail:Chat mainVerdict=descheduled",
            "HANG restart deferred 30s pane=detail:Chat (episode-saturated; elevated bar 120s)",
            "HANG recovered after 6.0s load=0.5",
            "HANG auto-restart after 30s pane=detail:Chat load=0.5",
        ]

        // Exercise the unmarked state independently of earlier UI tests.
        for line in logged + persisted {
            XCTAssertEqual(RenderWatch.windowTaggedLine(line, window: { nil }), line + " window=?")
        }
        RenderWatch.markWindow("admiral")
        defer { RenderWatch.markWindow("?") }
        for line in logged + persisted {
            // Planted red: a no-op markWindow or a dropped suffix fails this comparison.
            XCTAssertEqual(RenderWatch.windowTaggedLine(line), line + " window=admiral")
        }
        XCTAssertEqual(RenderWatch.windowTaggedLine("WATCH alive"), "WATCH alive")

        #if DEBUG
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: root) }
        let file = root.appendingPathComponent("render_storms.log")
        for line in persisted { RenderWatch.persistForTesting(line, to: file) }
        let written = try String(contentsOf: file, encoding: .utf8).split(separator: "\n")
        XCTAssertEqual(written.count, persisted.count)
        for (record, line) in zip(written, persisted) {
            XCTAssertTrue(record.hasSuffix(" " + line + " window=admiral"), String(record))
        }
        #endif
    }
}
