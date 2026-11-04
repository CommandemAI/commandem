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

    // A test that forgets pathOverride must never reach the owner's real
    // journal under the support dir (fixture rows were landing there).
    func testDefaultPathUnderXCTestIsPrivateNotTheRealJournal() {
        InteractionEventJournal.pathOverride = nil
        let url = InteractionEventJournal.url
        XCTAssertFalse(url.path.hasPrefix(ThemeStore.supportDir.path), url.path)
        XCTAssertTrue(url.lastPathComponent.contains("\(getpid())"), url.path)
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

    func testSuggestionCandidatesStayDistinctAndIncognitoWritesNothing() throws {
        try Data(0..<32).write(to: dir.appendingPathComponent("interaction_event_salt"))
        for (rank, suggestionID) in ["suggestion-1", "suggestion-2"].enumerated() {
            InteractionEventJournal.append(
                InteractionEventRecord(
                    eventID: "impression-1", family: "suggestion", stage: "impressed",
                    projectID: "Commandem", provider: "codex", accountID: "work",
                    model: "gpt-6-sol", surface: "chat", source: "conversation_inventory",
                    suggestionID: suggestionID, impressionID: "impression-1",
                    privacyMode: "standard", suggestionFamily: "starter",
                    generationPath: "history_retrieval", cacheState: "miss",
                    scorer: "suggest_retrieve", scorerVersion: "v1", rank: rank + 1,
                    candidateCount: 2, tokensKnown: false, costKnown: true),
                incognito: false)
        }
        InteractionEventJournal.append(
            InteractionEventRecord(
                eventID: "impression-private", family: "suggestion", stage: "impressed",
                projectID: "Commandem", surface: "chat", source: "conversation_inventory",
                suggestionID: "suggestion-private", impressionID: "impression-private",
                privacyMode: "incognito", suggestionFamily: "starter",
                generationPath: "history_retrieval", rank: 1),
            incognito: true)
        InteractionEventJournal.flushForTesting()
        let text = try String(contentsOf: InteractionEventJournal.url, encoding: .utf8)
        XCTAssertEqual(text.split(separator: "\n").count, 2)
        XCTAssertTrue(text.contains(#""suggestion_id":"suggestion-1""#))
        XCTAssertTrue(text.contains(#""suggestion_id":"suggestion-2""#))
        XCTAssertFalse(text.contains("suggestion-private"))
        XCTAssertFalse(text.contains(#""account_id":"work""#))
        XCTAssertTrue(text.contains(#""cost_known":true"#))
    }

    func testSuggestionCandidateRequiresIdentityAndRank() {
        let invalid = InteractionEventRecord(
            eventID: "impression-1", family: "suggestion", stage: "impressed",
            projectID: "Commandem", surface: "chat", source: "conversation_inventory",
            impressionID: "impression-1", privacyMode: "standard",
            suggestionFamily: "starter", generationPath: "history_retrieval")
        XCTAssertNil(invalid.line())
    }

    func testNotificationEvidenceRequiresBoundedIdentitySourceAndAction() throws {
        let row = InteractionEventRecord(
            eventID: "notification-1", family: "notification", stage: "acted",
            notificationID: "notification-1", surface: "notification_center",
            source: "plan", actionClass: "approve", privacyMode: "unknown")
        let line = try XCTUnwrap(row.line())
        XCTAssertTrue(line.contains(#""family":"notification""#))
        XCTAssertTrue(line.contains(#""action_class":"approve""#))
        XCTAssertFalse(line.contains("title"))
        XCTAssertNil(InteractionEventRecord(
            eventID: "notification-2", family: "notification", stage: "acted",
            notificationID: "notification-2", surface: "notification_center",
            source: "plan", privacyMode: "unknown").line())
        XCTAssertNotNil(InteractionEventRecord(
            eventID: "notification-3", family: "notification", stage: "requested",
            attempt: 2, outcome: "attempted", notificationID: "notification-3",
            surface: "native", source: "plan", privacyMode: "standard").line())
        XCTAssertNil(InteractionEventRecord(
            eventID: "notification-4", family: "notification", stage: "requested",
            attempt: 0, outcome: "attempted", notificationID: "notification-4",
            surface: "native", source: "plan", privacyMode: "standard").line())
    }

    func testVoiceEvidenceIsContentFreeAndCategorical() throws {
        let row = VoiceInteractionEvidence.row(
            id: "voice-1", stage: "executed", source: "command", surface: "composer",
            outcome: "succeeded", action: "queue", privacyMode: .standard)
        let line = try XCTUnwrap(row.line())
        XCTAssertTrue(line.contains(#""family":"voice""#))
        XCTAssertTrue(line.contains(#""action_class":"queue""#))
        XCTAssertFalse(line.contains("transcript"))
        XCTAssertFalse(line.contains("microphone_name"))
        XCTAssertNil(VoiceInteractionEvidence.row(
            id: "voice-2", stage: "executed", source: "command", surface: "composer",
            outcome: "succeeded", action: "private command", privacyMode: .standard).line())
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

    func testAppLifecycleRowRequiresReleaseAttributionAndFixedCategories() throws {
        let release = AppResponsivenessEvidence.Release(
            version: "1.2.3", build: "45", revision: "abcdef01")
        let row = AppResponsivenessEvidence.row(
            id: "app-1", stage: "first_usable", source: "process",
            surface: "chat", outcome: "ready", elapsedMS: 240,
            release: release)
        let line = try XCTUnwrap(row.line())
        XCTAssertTrue(line.contains(#""family":"app""#))
        XCTAssertTrue(line.contains(#""app_version":"1.2.3""#))
        XCTAssertTrue(line.contains(#""app_build":"45""#))
        XCTAssertTrue(line.contains(#""app_revision":"abcdef01""#))

        XCTAssertNil(InteractionEventRecord(
            eventID: "app-2", family: "app", stage: "first_usable",
            outcome: "ready", surface: "chat", source: "process").line())
        XCTAssertNil(AppResponsivenessEvidence.row(
            id: "app-3", stage: "raw_content", source: "process",
            surface: "chat", outcome: "ready", release: release).line())
    }

    // Trigger (unit 5, 2026-11-04): notification rows shared a 1 MiB file with
    // chatty chat/suggestion rows, so the byte trim dropped them within hours.
    func testNotificationRowsGoToTheirOwnFileAndSurviveChatTrim() throws {
        let notification = InteractionEventRecord(
            eventID: "notification-keep", family: "notification", stage: "requested",
            notificationID: "notification-keep", surface: "native", source: "attention")
        InteractionEventJournal.append(notification, incognito: false)
        // Enough chat rows to force the 1 MiB trim of the shared journal at least once.
        for i in 0..<6_000 {
            InteractionEventJournal.append(
                InteractionEventRecord(eventID: "chat-\(i)", stage: "submitted",
                                       turnID: String(repeating: "x", count: 200)),
                incognito: false)
        }
        InteractionEventJournal.flushForTesting()
        let own = dir.appendingPathComponent("interaction_notifications.jsonl")
        let text = try String(contentsOf: own, encoding: .utf8)
        XCTAssertTrue(text.contains("notification-keep"))
        let chat = try String(contentsOf: InteractionEventJournal.url, encoding: .utf8)
        XCTAssertFalse(chat.contains("notification-keep"))
        XCTAssertFalse(chat.contains("chat-0\""), "the trim should have run")
    }

    // Review item 5: the split is keyed on the default file name. A test (or
    // caller) that overrides the path to any other name keeps every family in
    // that one file. Explicit so a renamed override is not mistaken for a bug.
    func testCustomOverrideNameDisablesTheNotificationSplit() throws {
        let custom = dir.appendingPathComponent("custom-journal.jsonl")
        InteractionEventJournal.pathOverride = custom
        InteractionEventJournal.resetForTesting()
        InteractionEventJournal.append(
            InteractionEventRecord(
                eventID: "notification-custom", family: "notification", stage: "requested",
                notificationID: "notification-custom", surface: "native", source: "attention"),
            incognito: false)
        InteractionEventJournal.flushForTesting()
        XCTAssertEqual(InteractionEventJournal.target(forFamily: "notification"), custom)
        XCTAssertTrue(try String(contentsOf: custom, encoding: .utf8).contains("notification-custom"))
        XCTAssertFalse(FileManager.default.fileExists(
            atPath: dir.appendingPathComponent("interaction_notifications.jsonl").path))
    }

    // Review item 2: Go's store.WithLock holds `<file>.lck`. The app must take
    // the same lock, or a trim/scrub from a stale read drops the Go writer's rows.
    func testAppendWaitsForTheSharedLockFile() throws {
        let target = dir.appendingPathComponent("interaction_notifications.jsonl")
        let lck = target.path + ".lck"
        let fd = Darwin.open(lck, O_CREAT | O_RDWR, 0o644)
        XCTAssertGreaterThanOrEqual(fd, 0)
        XCTAssertEqual(flock(fd, LOCK_EX), 0)
        InteractionEventJournal.append(
            InteractionEventRecord(
                eventID: "notification-locked", family: "notification", stage: "requested",
                notificationID: "notification-locked", surface: "native", source: "attention"),
            incognito: false)
        Thread.sleep(forTimeInterval: 0.4)
        XCTAssertFalse(FileManager.default.fileExists(atPath: target.path),
                       "append must not write while another process holds the lock")
        XCTAssertEqual(flock(fd, LOCK_UN), 0)
        Darwin.close(fd)
        InteractionEventJournal.flushForTesting()
        XCTAssertTrue(try String(contentsOf: target, encoding: .utf8).contains("notification-locked"))
    }

    // Review item 3: the first-open scrub must not re-encode rows it did not
    // change; a Go-written row carries fields this struct does not know.
    func testScrubKeepsGoWrittenRowBytes() throws {
        let fm = FileManager.default
        let old = InteractionEventRecord(eventID: "old", stage: "submitted",
                                         observedAt: Date(timeIntervalSinceNow: -60 * 24 * 3600))
        var goRow = try XCTUnwrap(InteractionEventRecord(eventID: "go-row", stage: "submitted").line())
        goRow.removeLast()
        goRow += #","go_only_field":"keep-me"}"#
        let path = InteractionEventJournal.url
        try ((try XCTUnwrap(old.line())) + "\n" + goRow + "\n")
            .write(to: path, atomically: true, encoding: .utf8)
        XCTAssertTrue(fm.fileExists(atPath: path.path))
        InteractionEventJournal.append(
            InteractionEventRecord(eventID: "new", stage: "submitted"), incognito: false)
        InteractionEventJournal.flushForTesting()
        let text = try String(contentsOf: path, encoding: .utf8)
        XCTAssertFalse(text.contains(#""event_id":"old""#), "expired row should be scrubbed")
        XCTAssertTrue(text.contains(#""go_only_field":"keep-me""#), "Go-only field was dropped")
    }
}
