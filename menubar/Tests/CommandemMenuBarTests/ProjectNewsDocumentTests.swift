import AppKit
import ProjectNewsContract
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ProjectNewsDocumentTests: XCTestCase {
    private func snapshot(_ id: String, title: String, count: Int = 5) throws -> ProjectNewsSnapshot {
        // group_count/group_oldest_ts (per event) and stale_runs_dropped
        // (top level) are REQUIRED fields on the generated contract
        // (Mission: m-6719091c); 0/"" is the "ungrouped"/"nothing dropped"
        // sentinel a real response sends.
        let events: [[String: Any]] = (0..<count).map { index in
            ["id": "duplicate-legacy-id", "project": "synthetic-news", "kind": "unknown-future-kind",
             "ts": "2026-10-20T12:34:56Z", "title": title + String(index),
             "url": "file:///private/never-open-this",
             "group_count": 0, "group_oldest_ts": ""]
        }
        let data = try JSONSerialization.data(withJSONObject: [
            "project": "synthetic-news", "snapshot_id": id,
            "observed_from": "2026-10-20T12:34:56Z", "observed_at": "2026-10-20T12:34:57Z",
            "refresh_ms": 15_000, "coverage": "recent_retained_snapshot", "older": "not_supported",
            "limit": 5, "git_commit_limit": 10, "count": events.count, "stale_runs_dropped": 0, "events": events,
        ])
        return ProjectNewsSnapshot(response: try JSONDecoder().decode(ProjectNewsResponse.self, from: data))
    }

    func testSameSnapshotKeepsTheExactDocumentUntilExplicitReplacement() throws {
        let memo = ProjectNewsDocumentMemo()
        let one = try snapshot("one", title: "Original")
        let original = memo.text(for: one, rows: one.rows, maxRows: 5, filterKey: "k")
        for _ in 0..<25 {
            let again = try snapshot("one", title: "Digest is the equality token")
            XCTAssertTrue(memo.text(for: again, rows: again.rows, maxRows: 5, filterKey: "k") === original)
        }
        let two = try snapshot("two", title: "Changed")
        let next = memo.text(for: two, rows: two.rows, maxRows: 5, filterKey: "k")
        XCTAssertFalse(next === original)
        XCTAssertTrue(next.string.contains("Changed"))
        XCTAssertFalse(original.string.contains("Changed"))
    }

    func testAFilterKeyChangeInvalidatesTheMemoLikeASnapshotChangeDoes() throws {
        let memo = ProjectNewsDocumentMemo()
        let value = try snapshot("one", title: "Original")
        let allRows = memo.text(for: value, rows: value.rows, maxRows: 5, filterKey: "all")
        let sameRowsDifferentKey = memo.text(for: value, rows: value.rows, maxRows: 5, filterKey: "attention")
        XCTAssertFalse(allRows === sameRowsDifferentKey,
                       "a filter change must invalidate the cache even when the snapshot id is unchanged")
    }

    func testMaxRowsChangeInvalidatesTheMemoLikeASnapshotChangeDoes() throws {
        let memo = ProjectNewsDocumentMemo()
        let value = try snapshot("one", title: "Original", count: 12)
        let five = memo.text(for: value, rows: value.rows, maxRows: 5, filterKey: "k|5")
        let ten = memo.text(for: value, rows: value.rows, maxRows: 10, filterKey: "k|10")
        XCTAssertFalse(five === ten,
                       "a maxRows change (e.g. a window resize) must invalidate the cache like a filter change does")
        XCTAssertEqual(Set(linkIndices(five)).count, 5)
        XCTAssertEqual(Set(linkIndices(ten)).count, 10)
    }

    private func linkIndices(_ text: NSAttributedString) -> [Int] {
        var urls: [URL] = []
        text.enumerateAttribute(.link, in: NSRange(location: 0, length: text.length)) { link, _, _ in
            if let url = link as? URL { urls.append(url) }
        }
        return urls.compactMap { Int($0.lastPathComponent) }
    }

    func testPhysicalDocumentBoundAndOpaqueLinksDoNotExpandLegacyIdentity() throws {
        let long = String(repeating: "e\u{0301}", count: 100_000) + "\n\rInjected row\0"
        let value = try snapshot("bounded", title: long)
        let text = ProjectNewsDocumentMemo().text(for: value, rows: value.rows, maxRows: 5, filterKey: "k")
        XCTAssertLessThanOrEqual(text.string.utf8.count, 8192)
        XCTAssertEqual(text.string.filter { $0 == "\n" }.count, 10)
        var urls: [URL] = []
        text.enumerateAttribute(.link, in: NSRange(location: 0, length: text.length)) { link, _, _ in
            if let url = link as? URL { urls.append(url) }
        }
        XCTAssertEqual(Set(urls.map(\.scheme)), ["news-row"])
        XCTAssertEqual(Set(urls.map(\.host)), ["record"])
        XCTAssertEqual(Set(urls.map(\.lastPathComponent)), Set((0..<5).map(String.init)))
        XCTAssertFalse(text.string.contains("file:///"))
        XCTAssertFalse(text.string.contains("duplicate-legacy-id"))
        XCTAssertEqual(value.rows.count, 5)
        XCTAssertEqual(Set(value.rows.map(\.id)).count, 5, "Duplicate legacy IDs retain snapshot-index identity")
    }
}
