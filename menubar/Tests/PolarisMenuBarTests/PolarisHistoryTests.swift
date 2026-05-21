import XCTest
@testable import PolarisMenuBar

// Tests for PolarisHistory.Entry: decodes the per-line shape of
// polaris history. The Activity tab depends on this struct to
// render state-transition events.
final class PolarisHistoryTests: XCTestCase {

    func testDecodeEntryWithOkDetail() throws {
        // check_recovered carries the ok flag in the detail object.
        let json = """
        {"ts":"2026-05-21T08:00:00Z","project":"Polaris",
         "event":"check_recovered","detail":{"ok":true}}
        """.data(using: .utf8)!
        let e = try JSONDecoder().decode(PolarisHistory.Entry.self, from: json)
        XCTAssertEqual(e.project, "Polaris")
        XCTAssertEqual(e.event, "check_recovered")
        XCTAssertEqual(e.detail?.ok, true)
    }

    func testDecodeEntryWithoutDetail() throws {
        // Some event types (started, stopped) have no detail.
        let json = """
        {"ts":"2026-05-21T08:00:00Z","project":"X","event":"started"}
        """.data(using: .utf8)!
        let e = try JSONDecoder().decode(PolarisHistory.Entry.self, from: json)
        XCTAssertNil(e.detail)
    }

    func testEntryIDStableAcrossDecodes() throws {
        // Identifiable.id must be deterministic per (ts, project, event)
        // tuple so the SwiftUI ForEach doesn't re-mount on refresh.
        let json = """
        {"ts":"2026-05-21T08:00:00Z","project":"P","event":"e"}
        """.data(using: .utf8)!
        let a = try JSONDecoder().decode(PolarisHistory.Entry.self, from: json)
        let b = try JSONDecoder().decode(PolarisHistory.Entry.self, from: json)
        XCTAssertEqual(a.id, b.id)
    }
}
