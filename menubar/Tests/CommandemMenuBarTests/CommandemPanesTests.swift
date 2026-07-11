import XCTest
@testable import CommandemMenuBar

// Tests for the testable logic extracted from CommandemPanes.swift:
// date grouping (groupEntriesByDay), time formatting (formatShortTime),
// and CommandemHistory.Entry decoding. The pane views themselves are
// SwiftUI (tested via the snapshot baseline); this suite covers the
// pure-data path.
final class CommandemPanesTests: XCTestCase {

    // MARK: - groupEntriesByDay

    func testGroupEntriesByDayEmptyInput() {
        let groups = groupEntriesByDay([])
        XCTAssertTrue(groups.isEmpty, "empty input must produce zero groups")
    }

    func testGroupEntriesByDaySingleEntry() {
        // A single entry far in the past (not today/yesterday).
        let e = makeEntry(ts: "2025-01-15T10:00:00.000Z", project: "A", event: "check_ok")
        let groups = groupEntriesByDay([e])
        XCTAssertEqual(groups.count, 1)
        XCTAssertEqual(groups[0].entries.count, 1)
        // The label should be a readable date (not "Today"/"Yesterday"
        // since it's far in the past).
        XCTAssertFalse(groups[0].label.isEmpty)
        XCTAssertNotEqual(groups[0].label, "Today")
        XCTAssertNotEqual(groups[0].label, "Yesterday")
    }

    func testGroupEntriesByDayTodayLabel() {
        // An entry with today's timestamp.
        let now = ISO8601DateFormatter()
        now.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        let ts = now.string(from: Date())
        let e = makeEntry(ts: ts, project: "B", event: "check_ok")
        let groups = groupEntriesByDay([e])
        XCTAssertEqual(groups.count, 1)
        XCTAssertEqual(groups[0].label, "Today")
    }

    func testGroupEntriesByDayYesterdayLabel() {
        let yesterday = Calendar.current.date(byAdding: .day, value: -1, to: Date())!
        let fmt = ISO8601DateFormatter()
        fmt.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        let ts = fmt.string(from: yesterday)
        let e = makeEntry(ts: ts, project: "C", event: "finished")
        let groups = groupEntriesByDay([e])
        XCTAssertEqual(groups.count, 1)
        XCTAssertEqual(groups[0].label, "Yesterday")
    }

    func testGroupEntriesByDayMultipleDays() {
        // Two entries on different dates produce two groups.
        let e1 = makeEntry(ts: "2025-03-01T08:00:00.000Z", project: "X", event: "a")
        let e2 = makeEntry(ts: "2025-03-02T09:00:00.000Z", project: "X", event: "b")
        let groups = groupEntriesByDay([e1, e2])
        XCTAssertEqual(groups.count, 2, "entries on different days must be in separate groups")
        XCTAssertEqual(groups[0].entries.count, 1)
        XCTAssertEqual(groups[1].entries.count, 1)
    }

    func testGroupEntriesByDaySameDayBatched() {
        // Two entries on the same date end up in one group.
        let e1 = makeEntry(ts: "2025-03-01T08:00:00.000Z", project: "X", event: "a")
        let e2 = makeEntry(ts: "2025-03-01T09:30:00.000Z", project: "X", event: "b")
        let groups = groupEntriesByDay([e1, e2])
        XCTAssertEqual(groups.count, 1)
        XCTAssertEqual(groups[0].entries.count, 2)
    }

    func testGroupEntriesByDayUnparseableTimestamp() {
        // A garbage timestamp falls back to prefix(10) as the label.
        let e = makeEntry(ts: "not-a-date", project: "Y", event: "x")
        let groups = groupEntriesByDay([e])
        XCTAssertEqual(groups.count, 1)
        XCTAssertEqual(groups[0].label, "not-a-date")
    }

    // MARK: - formatShortTime

    func testFormatShortTimeValidTimestamp() {
        // A valid ISO8601 timestamp should produce a non-empty short
        // time string (locale-dependent, so just check it's nonempty
        // and doesn't return the raw prefix fallback).
        let result = formatShortTime("2025-06-15T14:30:00.000Z")
        XCTAssertFalse(result.isEmpty)
        // The fallback is prefix(16) of the input; a valid parse
        // should NOT return that.
        XCTAssertNotEqual(result, "2025-06-15T14:30")
    }

    func testFormatShortTimeUnparseableFallsBackToPrefix() {
        let result = formatShortTime("garbage-timestamp-value-here")
        XCTAssertEqual(result, "garbage-timestam",
                       "unparseable ts must fall back to prefix(16)")
    }

    func testFormatShortTimeWithFractionalSeconds() {
        // The fractional-seconds ISO8601 variant must parse correctly.
        let result = formatShortTime("2025-06-15T14:30:00.123456Z")
        XCTAssertFalse(result.isEmpty)
        XCTAssertNotEqual(result, "2025-06-15T14:30")
    }

    // MARK: - CommandemHistory.Entry decoding

    func testHistoryEntryDecoding() throws {
        let json = """
        {"ts":"2026-05-20T10:00:00.000Z","project":"commandem",
         "event":"check_failed","detail":{"exit_code":1,"ok":false}}
        """.data(using: .utf8)!
        let e = try JSONDecoder().decode(CommandemHistory.Entry.self, from: json)
        XCTAssertEqual(e.project, "commandem")
        XCTAssertEqual(e.event, "check_failed")
        XCTAssertEqual(e.detail?.exitCode, 1)
        XCTAssertEqual(e.detail?.ok, false)
    }

    func testHistoryEntryDecodingWithoutDetail() throws {
        let json = """
        {"ts":"2026-05-20T10:00:00.000Z","project":"beacon","event":"recovered"}
        """.data(using: .utf8)!
        let e = try JSONDecoder().decode(CommandemHistory.Entry.self, from: json)
        XCTAssertEqual(e.project, "beacon")
        XCTAssertEqual(e.event, "recovered")
        XCTAssertNil(e.detail)
    }

    func testHistoryEntryIdentifiable() throws {
        // Two entries with different ts/project/event must have
        // distinct IDs (the Identifiable conformance).
        let a = makeEntry(ts: "2026-05-20T10:00:00.000Z", project: "A", event: "x")
        let b = makeEntry(ts: "2026-05-20T11:00:00.000Z", project: "B", event: "y")
        XCTAssertNotEqual(a.id, b.id)
    }

    func testHistoryEntryIDDeterministic() throws {
        // Same fields produce the same id (ts + project + event).
        let a = makeEntry(ts: "2026-01-01T00:00:00.000Z", project: "P", event: "e")
        let b = makeEntry(ts: "2026-01-01T00:00:00.000Z", project: "P", event: "e")
        XCTAssertEqual(a.id, b.id)
    }

    // MARK: - helpers

    private func makeEntry(ts: String, project: String,
                           event: String) -> CommandemHistory.Entry {
        let json = """
        {"ts":"\(ts)","project":"\(project)","event":"\(event)"}
        """.data(using: .utf8)!
        return try! JSONDecoder().decode(CommandemHistory.Entry.self, from: json)
    }
}
