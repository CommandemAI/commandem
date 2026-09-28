import XCTest
@testable import CommandemMenuBar

final class InteractionEventJournalTests: XCTestCase {
    private var dir: URL!
    override func setUp() {
        super.setUp()
        dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        InteractionEventJournal.pathOverride = dir.appendingPathComponent("interaction_events.jsonl")
        InteractionEventJournal.resetForTesting()
    }
    override func tearDown() {
        InteractionEventJournal.flushForTesting()
        InteractionEventJournal.pathOverride = nil
        InteractionEventJournal.resetForTesting()
        try? FileManager.default.removeItem(at: dir)
        super.tearDown()
    }

    func testContentFreeSchemaAndIdempotence() throws {
        try Data(0..<32).write(to: dir.appendingPathComponent("interaction_event_salt"))
        let event = InteractionEventRecord(eventID: "turn-1", stage: "submitted",
            runID: "run-1",
            provider: "codex", accountID: "profile-a", requestedModel: "gpt-6-sol",
            requestedEffort: "high", source: "composer")
        InteractionEventJournal.append(event, incognito: false)
        InteractionEventJournal.append(event, incognito: false)
        InteractionEventJournal.flushForTesting()
        let text = try String(contentsOf: InteractionEventJournal.url, encoding: .utf8)
        XCTAssertEqual(text.split(separator: "\n").count, 1)
        XCTAssertTrue(text.contains(#""event_id":"turn-1""#))
        XCTAssertTrue(text.contains(#""run_id":"run-1""#))
        XCTAssertTrue(text.contains(#""requested_effort":"high""#))
        XCTAssertTrue(text.contains(#""account_id":"acct-e07f7458c6162389e363d9d4""#))
        XCTAssertTrue(text.contains(#""account_id_kind":"hmac-sha256-v1""#))
        XCTAssertFalse(text.contains("profile-a"))
        for forbidden in ["prompt", "transcript", "arguments", "diff", "audio"] {
            XCTAssertFalse(text.contains("\"\(forbidden)\""))
        }
        let attrs = try FileManager.default.attributesOfItem(atPath: InteractionEventJournal.url.path)
        XCTAssertEqual((attrs[.posixPermissions] as? NSNumber)?.intValue, 0o600)
    }

    func testAccountPrefixCannotBypassPseudonymization() throws {
        try Data(0..<32).write(to: dir.appendingPathComponent("interaction_event_salt"))
        InteractionEventJournal.append(
            InteractionEventRecord(eventID: "turn-prefix", stage: "submitted",
                                   provider: "codex", accountID: "acct-personal"),
            incognito: false)
        InteractionEventJournal.flushForTesting()
        let text = try String(contentsOf: InteractionEventJournal.url, encoding: .utf8)
        XCTAssertTrue(text.contains(#""account_id":"acct-a59798cb6736b5a7d0738ad1""#))
        XCTAssertFalse(text.contains(#""account_id":"acct-personal""#))
    }

    func testIncognitoAndFreeFormCategoryWriteNothing() {
        InteractionEventJournal.append(InteractionEventRecord(eventID: "turn-1", stage: "eligible"), incognito: true)
        InteractionEventJournal.append(InteractionEventRecord(eventID: "turn-2", stage: "failed", reason: "raw secret text"), incognito: false)
        InteractionEventJournal.flushForTesting()
        XCTAssertFalse(FileManager.default.fileExists(atPath: InteractionEventJournal.url.path))
    }

    func testHistoryCountsAndMonotonicLatencyRoundTrip() throws {
        let row = InteractionEventRecord(eventID: "session-1", stage: "history_reconciled",
            outcome: "merged", elapsedMS: 42, sessionID: "session-1",
            preloadCount: 150, replayCount: 12, keptCount: 150)
        let data = try XCTUnwrap(row.line()?.data(using: .utf8))
        let decoded = try JSONDecoder().decode(InteractionEventRecord.self, from: data)
        XCTAssertEqual(decoded.elapsed_ms, 42)
        XCTAssertEqual(decoded.preload_count, 150)
        XCTAssertEqual(decoded.replay_count, 12)
        XCTAssertEqual(decoded.kept_count, 150)
    }

    func testAppendPrunesRowsOutsideThirtyDayRetention() throws {
        let old = InteractionEventRecord(eventID: "old", stage: "submitted",
            observedAt: Date().addingTimeInterval(-31 * 24 * 60 * 60))
        try XCTUnwrap(old.line()).appending("\n").write(to: InteractionEventJournal.url,
            atomically: true, encoding: .utf8)
        InteractionEventJournal.append(
            InteractionEventRecord(eventID: "recent", stage: "submitted"),
            incognito: false)
        InteractionEventJournal.flushForTesting()
        let text = try String(contentsOf: InteractionEventJournal.url, encoding: .utf8)
        XCTAssertFalse(text.contains(#""event_id":"old""#))
        XCTAssertTrue(text.contains(#""event_id":"recent""#))
    }
}
