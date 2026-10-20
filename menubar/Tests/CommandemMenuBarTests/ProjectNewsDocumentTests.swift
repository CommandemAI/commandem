import AppKit
import ProjectNewsContract
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ProjectNewsDocumentTests: XCTestCase {
    private func snapshot(_ id: String, title: String, count: Int = 5) throws -> ProjectNewsSnapshot {
        let events = (0..<count).map { index in
            ["id": "duplicate-legacy-id", "project": "synthetic-news", "kind": "unknown-future-kind",
             "ts": "2026-10-20T12:34:56Z", "title": title + String(index),
             "url": "file:///private/never-open-this"]
        }
        let data = try JSONSerialization.data(withJSONObject: [
            "project": "synthetic-news", "snapshot_id": id,
            "observed_from": "2026-10-20T12:34:56Z", "observed_at": "2026-10-20T12:34:57Z",
            "refresh_ms": 15_000, "coverage": "recent_retained_snapshot", "older": "not_supported",
            "limit": 5, "git_commit_limit": 10, "count": events.count, "events": events,
        ])
        return ProjectNewsSnapshot(response: try JSONDecoder().decode(ProjectNewsResponse.self, from: data))
    }

    func testSameSnapshotKeepsTheExactDocumentUntilExplicitReplacement() throws {
        let memo = ProjectNewsDocumentMemo()
        let original = try memo.text(for: snapshot("one", title: "Original"))
        for _ in 0..<25 {
            XCTAssertTrue(try memo.text(for: snapshot("one", title: "Digest is the equality token")) === original)
        }
        let next = try memo.text(for: snapshot("two", title: "Changed"))
        XCTAssertFalse(next === original)
        XCTAssertTrue(next.string.contains("Changed"))
        XCTAssertFalse(original.string.contains("Changed"))
    }

    func testPhysicalDocumentBoundAndOpaqueLinksDoNotExpandLegacyIdentity() throws {
        let long = String(repeating: "e\u{0301}", count: 100_000) + "\n\rInjected row\0"
        let value = try snapshot("bounded", title: long)
        let text = ProjectNewsDocumentMemo().text(for: value)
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
