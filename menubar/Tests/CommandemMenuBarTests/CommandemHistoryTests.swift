import XCTest
@testable import CommandemMenuBar

// Tests for CommandemHistory.Entry: decodes the per-line shape of
// commandem history. The Activity tab depends on this struct to
// render state-transition events.
final class CommandemHistoryTests: XCTestCase {

    func testDecodeEntryWithOkDetail() throws {
        // check_recovered carries the ok flag in the detail object.
        let json = """
        {"ts":"2026-05-21T08:00:00Z","project":"Commandem",
         "event":"check_recovered","detail":{"ok":true}}
        """.data(using: .utf8)!
        let e = try JSONDecoder().decode(CommandemHistory.Entry.self, from: json)
        XCTAssertEqual(e.project, "Commandem")
        XCTAssertEqual(e.event, "check_recovered")
        XCTAssertEqual(e.detail?.ok, true)
    }

    func testDecodeEntryWithoutDetail() throws {
        // Some event types (started, stopped) have no detail.
        let json = """
        {"ts":"2026-05-21T08:00:00Z","project":"X","event":"started"}
        """.data(using: .utf8)!
        let e = try JSONDecoder().decode(CommandemHistory.Entry.self, from: json)
        XCTAssertNil(e.detail)
    }

    func testEntryIDStableAcrossDecodes() throws {
        // Identifiable.id must be deterministic per (ts, project, event)
        // tuple so the SwiftUI ForEach doesn't re-mount on refresh.
        let json = """
        {"ts":"2026-05-21T08:00:00Z","project":"P","event":"e"}
        """.data(using: .utf8)!
        let a = try JSONDecoder().decode(CommandemHistory.Entry.self, from: json)
        let b = try JSONDecoder().decode(CommandemHistory.Entry.self, from: json)
        XCTAssertEqual(a.id, b.id)
    }
}
