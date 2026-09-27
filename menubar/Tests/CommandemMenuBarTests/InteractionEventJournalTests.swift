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
        for forbidden in ["prompt", "transcript", "arguments", "diff", "audio"] {
            XCTAssertFalse(text.contains("\"\(forbidden)\""))
        }
        let attrs = try FileManager.default.attributesOfItem(atPath: InteractionEventJournal.url.path)
        XCTAssertEqual((attrs[.posixPermissions] as? NSNumber)?.intValue, 0o600)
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
}
