import Foundation
import XCTest
@testable import CommandemMenuBar

final class HistoryPageTraceTests: XCTestCase {
    private final class Lines: @unchecked Sendable {
        let lock = NSLock()
        var values: [String] = []
        func add(_ value: String) { lock.lock(); defer { lock.unlock() }; values.append(value) }
        func snapshot() -> [String] { lock.lock(); defer { lock.unlock() }; return values }
    }
    func testRefusedReadNamesTheFailureWithoutLeakingCursorOrContents() async {
        let scope = HistoryPageStore.Scope(chatObject: UUID(), commandemIdentity: "owned-cli", project: "owned-project", workbench: false,
            provider: "codex", account: "default", session: "owned-session", chatGeneration: 1, presentationGeneration: 1)
        var store = HistoryPageStore()
        try! store.bind(scope, latest: [], metadata: .init(hasMore: true, nextCursor: "CURSOR_PRIVATE_SENTINEL", limitation: nil))
        let request = store.begin()!
        let lines = Lines()
        let result = await HistoryPageFetch.read(.init(executable: "/never-invoke", request: request, representation: "response_item", limit: 0), trace: lines.add)
        XCTAssertNotNil(result.capture.failure)
        let recorded = lines.snapshot()
        XCTAssertEqual(recorded.count, 2)
        XCTAssertTrue(recorded.contains { $0.contains("HISTORY-PAGE-LOAD") && $0.contains("provider=codex") })
        XCTAssertTrue(recorded.contains { $0.contains("HISTORY-PAGE-FAILED") && $0.contains("invalidRequest") && $0.contains("elapsed_ms=") })
        XCTAssertFalse(recorded.joined().contains("CURSOR_PRIVATE_SENTINEL"))
    }
    func testLoadedReadReportsCountsWithoutCopyingBody() async throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("history-trace-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false)
        defer { try? FileManager.default.removeItem(at: root) }
        let payload: [String: Any] = ["schema_version": 1, "history_page": ["schema_version": 1,
            "provider": "codex", "account": "default", "session": "owned-session", "representation": "response_item",
            "source_current": true, "has_more": false, "body_preview_limited": false,
            "rows": [["event": "message", "role": "assistant", "text": "PRIVATE_BODY_SENTINEL", "historical": true,
                "source_id": "src1", "record_revision": "revision1"]],
            "accounting": ["lookup_unbounded": true, "lookup_microseconds": 0, "source_bytes": 1,
                "metadata_bytes": 1, "witness_bytes": 1, "discovery_bytes": 1, "decoded_records": 1]]]
        let data = root.appendingPathComponent("page.json")
        try JSONSerialization.data(withJSONObject: payload).write(to: data)
        let fake = root.appendingPathComponent("reader")
        try ("#!/bin/sh\nexec /bin/cat '" + data.path + "'\n").write(to: fake, atomically: false, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: fake.path)
        let scope = HistoryPageStore.Scope(chatObject: UUID(), commandemIdentity: "owned-cli", project: "owned-project", workbench: false,
            provider: "codex", account: "default", session: "owned-session", chatGeneration: 1, presentationGeneration: 1)
        var store = HistoryPageStore()
        try store.bind(scope, latest: [], metadata: .init(hasMore: true, nextCursor: "CURSOR_PRIVATE_SENTINEL", limitation: nil))
        let lines = Lines()
        let result = await HistoryPageFetch.read(.init(executable: fake.path, request: store.begin()!, representation: "response_item", limit: 40), trace: lines.add)
        XCTAssertNil(result.capture.failure)
        XCTAssertFalse(result.decodeRejected)
        let recorded = lines.snapshot().joined(separator: "\n")
        XCTAssertTrue(recorded.contains("HISTORY-PAGE-LOADED rows=1 conversations=1 has_more=false"))
        XCTAssertFalse(recorded.contains("PRIVATE_BODY_SENTINEL"))
        XCTAssertFalse(recorded.contains("CURSOR_PRIVATE_SENTINEL"))
    }
}
