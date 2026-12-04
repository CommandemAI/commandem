import Foundation
import XCTest
@testable import CommandemMenuBar

final class LagInstrumentsTests: XCTestCase {
    private let t0 = Date(timeIntervalSince1970: 1_800_000_000)

    func testStallUnderThresholdIsNotRecorded() {
        XCTAssertNil(StallJournal.entry(duration: 0.249, pane: "detail:Chat", window: "main", hang: false, now: t0))
    }

    func testStallAtThresholdCarriesPaneAndMillis() throws {
        let line = try XCTUnwrap(StallJournal.entry(duration: 0.25, pane: "detail:Files", window: "main", hang: false, now: t0))
        let obj = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(line.utf8)) as? [String: Any])
        XCTAssertEqual(obj["pane"] as? String, "detail:Files")
        XCTAssertEqual(obj["ms"] as? Int, 250)
        XCTAssertEqual(obj["kind"] as? String, "stall")
    }

    func testMemoryLineMatchesGoWireFields() throws {
        let line = MemoryJournal.line(now: t0, uptime: 300, resident: 1000, footprint: 2000)
        let obj = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(line.utf8)) as? [String: Any])
        XCTAssertEqual(Set(obj.keys), ["ts", "uptime_sec", "resident_bytes", "footprint_bytes"])
        XCTAssertEqual(obj["footprint_bytes"] as? Int, 2000)
    }

    func testAppendIsBoundedToKeepLines() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("lag-\(UUID())")
        defer { try? FileManager.default.removeItem(at: dir) }
        let url = dir.appendingPathComponent("x.jsonl")
        for i in 0..<50 { DiagnosticsJSONL.append("{\"i\":\(i)}", to: url, keepLines: 10, maxBytes: 100) }
        let lines = try String(contentsOf: url, encoding: .utf8).split(separator: "\n")
        XCTAssertLessThanOrEqual(lines.count, 20)
        XCTAssertEqual(lines.last, "{\"i\":49}")
    }

    func testCurrentBytesReadsThisProcess() {
        let b = MemoryJournal.currentBytes()
        XCTAssertGreaterThan(b.footprint, 0)
        XCTAssertGreaterThan(b.resident, 0)
    }

    func testMenuItemAbsentOutsideDevModePresentInside() {
        defer { DevMode.setForTesting(false) }
        DevMode.setForTesting(false)
        XCTAssertNil(LagCapture.menuItemTitle)
        DevMode.setForTesting(true)
        XCTAssertEqual(LagCapture.menuItemTitle, "Capture Lag Sample")
    }

    func testDevModeRuleMatchesGo() {
        XCTAssertFalse(DevMode.resolve(env: [:], prefOutput: nil))
        XCTAssertFalse(DevMode.resolve(env: [:], prefOutput: "(not set)"))
        XCTAssertFalse(DevMode.resolve(env: ["COMMANDEM_DEV": "true"], prefOutput: ""))
        XCTAssertTrue(DevMode.resolve(env: ["COMMANDEM_DEV": "1"], prefOutput: nil))
        XCTAssertTrue(DevMode.resolve(env: [:], prefOutput: "true\n"))
    }

    func testLoggersStartOnlyInDevMode() {
        defer { DevMode.setForTesting(false); MemoryJournal.stopForTesting() }
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("lag-gate-\(UUID())")
        defer { try? FileManager.default.removeItem(at: dir) }
        MemoryJournal.stopForTesting()
        DevMode.setForTesting(false)
        LagCapture.startLoggersIfDevMode(diagnosticsDir: dir)
        XCTAssertFalse(MemoryJournal.isRunning, "memory sampler must not start outside dev mode")
        DevMode.setForTesting(true)
        LagCapture.startLoggersIfDevMode(diagnosticsDir: dir)
        XCTAssertTrue(MemoryJournal.isRunning, "memory sampler must start in dev mode")
    }
}
