import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class LiveChatRelaunchPersistenceTests: XCTestCase {
    /// Polls until `condition` holds and returns at once when it does. A miss fails
    /// with a NAMED timeout (WAIT_TIMEOUT <what> ...) at a 10 s ceiling; the old
    /// loops gave up silently after 500 ms. COMMANDEM_TEST_PLANT_WAIT=<what> makes
    /// that named wait's condition never true (planted-bug control: it must fail
    /// with the named line, not hang).
    @discardableResult
    private func waitFor(_ what: String, ceiling: TimeInterval = 10,
                         file: StaticString = #filePath, line: UInt = #line,
                         _ condition: @MainActor () async -> Bool) async throws -> Bool {
        let planted = ProcessInfo.processInfo.environment["COMMANDEM_TEST_PLANT_WAIT"] == what
        let bound = planted ? min(ceiling, 1) : ceiling
        let start = ProcessInfo.processInfo.systemUptime
        while ProcessInfo.processInfo.systemUptime - start < bound {
            if !planted, await condition() { return true }
            try await Task.sleep(for: .milliseconds(5))
        }
        if !planted, await condition() { return true }
        let waited = ProcessInfo.processInfo.systemUptime - start
        XCTFail("WAIT_TIMEOUT \(what) waited=\(String(format: "%.2f", waited))s ceiling=\(bound)s planted=\(planted)",
                file: file, line: line)
        return false
    }

    private func root() throws -> URL {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("relaunch-store-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        return root
    }
    private var tab: LiveChatRelaunchPlan.Observed {
        .init(project: "Harbor", namespace: "Harbor", agent: "codex", account: "default",
              sessionID: "owned-exact-session", live: true, midTurn: true, privacy: "standard")
    }
    func testPrivateFrameIsRetainedUntilDispositionAndUnsafeFilesRefuse() throws {
        let root = try root()
        defer { try? FileManager.default.removeItem(at: root) }
        let dir = root.appendingPathComponent("journal")
        XCTAssertTrue(LiveChatRelaunchFile.write([tab], directory: dir))
        XCTAssertEqual(LiveChatRelaunchFile.take(directory: dir), [tab])
        XCTAssertEqual(LiveChatRelaunchFile.take(directory: dir), [tab])
        let canary = root.appendingPathComponent("canary")
        try Data("owned canary".utf8).write(to: canary)
        let file = dir.appendingPathComponent("previous-live.json")
        try FileManager.default.removeItem(at: file)
        try FileManager.default.createSymbolicLink(at: file, withDestinationURL: canary)
        XCTAssertNil(LiveChatRelaunchFile.take(directory: dir))
        XCTAssertFalse(LiveChatRelaunchFile.write([tab], directory: dir))
        XCTAssertEqual(try String(contentsOf: canary, encoding: .utf8), "owned canary")
        try FileManager.default.removeItem(at: file)
        XCTAssertEqual(Darwin.mkfifo(file.path, 0o600), 0)
        XCTAssertNil(LiveChatRelaunchFile.take(directory: dir), "nonregular input must refuse without waiting for a writer")
        try FileManager.default.removeItem(at: file)
        XCTAssertTrue(FileManager.default.createFile(atPath: file.path,
            contents: Data(repeating: 65, count: LiveChatRelaunchFile.byteLimit + 1), attributes: [.posixPermissions: 0o600]))
        XCTAssertNil(LiveChatRelaunchFile.take(directory: dir))
        let unsafe = root.appendingPathComponent("unsafe")
        try FileManager.default.createDirectory(at: unsafe, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o755])
        XCTAssertFalse(LiveChatRelaunchFile.write([tab], directory: unsafe))
        let alias = root.appendingPathComponent("alias")
        try FileManager.default.createSymbolicLink(at: alias, withDestinationURL: unsafe)
        XCTAssertNil(LiveChatRelaunchFile.take(directory: alias))
    }

    func testReplacementPreservesPrivatePrimaryBytesWithoutReplayingBackup() throws {
        let directory = try root()
        defer { try? FileManager.default.removeItem(at: directory) }
        let quit = Date(timeIntervalSinceReferenceDate: 100_000)
        let primary = directory.appendingPathComponent("previous-live.json")
        let backup = directory.appendingPathComponent("previous-live.json.prev")
        XCTAssertTrue(LiveChatRelaunchFile.write([tab], directory: directory, now: quit))
        let first = try Data(contentsOf: primary)
        XCTAssertTrue(LiveChatRelaunchFile.write([], directory: directory, now: quit))
        XCTAssertEqual(try Data(contentsOf: backup), first)
        XCTAssertEqual(try FileManager.default.attributesOfItem(atPath: backup.path)[.posixPermissions] as? Int, 0o600)
        XCTAssertEqual(LiveChatRelaunchFile.take(directory: directory, now: quit), [])
        try FileManager.default.removeItem(at: primary)
        XCTAssertEqual(LiveChatRelaunchFile.take(directory: directory, now: quit), [])
        try FileManager.default.removeItem(at: backup)
        try FileManager.default.createSymbolicLink(at: backup, withDestinationURL: primary)
        XCTAssertTrue(LiveChatRelaunchFile.write([tab], directory: directory, now: quit))
        XCTAssertFalse(LiveChatRelaunchFile.write([], directory: directory, now: quit))
        XCTAssertEqual(LiveChatRelaunchFile.take(directory: directory, now: quit), [tab])
    }

    func testTakeReportsCountAndConsumedWithoutReplayingFrame() async throws {
        let directory = try root()
        defer { try? FileManager.default.removeItem(at: directory) }
        XCTAssertTrue(LiveChatRelaunchFile.write([tab], directory: directory))
        var events: [String] = []
        let journal = LiveChatRelaunchJournal(directory: directory, issue: { events.append($0) })
        let first = await journal.take()
        let second = await journal.take()
        XCTAssertEqual(first, [tab])
        XCTAssertEqual(second, [])
        XCTAssertEqual(events, ["taken=1", "taken=0 reason=consumed"])
    }

    private actor Writer {
        var frames: [[LiveChatRelaunchPlan.Observed]] = []
        var gate: CheckedContinuation<Void, Never>?
        func write(_ frame: [LiveChatRelaunchPlan.Observed]) async -> Bool {
            frames.append(frame)
            if frames.count == 1 { await withCheckedContinuation { gate = $0 } }
            return true
        }
        func release() { gate?.resume(); gate = nil }
        var count: Int { frames.count }
    }
    func testOneWorkerCoalescesAndQuitBoundDoesNotInventCompletion() async throws {
        let root = try root()
        defer { try? FileManager.default.removeItem(at: root) }
        let writer = Writer()
        let journal = LiveChatRelaunchJournal(directory: root, reader: { [] }, writer: { await writer.write($0) })
        journal.submit([tab])
        try await waitFor("first write reaches the writer") { await writer.count == 1 }
        let firstCount = await writer.count
        XCTAssertEqual(firstCount, 1)
        journal.submit([])
        journal.submit([tab, tab])
        let quit = expectation(description: "finite quit callback reports unknown filesystem completion")
        journal.finishForQuit { succeeded in XCTAssertFalse(succeeded); quit.fulfill() }
        await fulfillment(of: [quit], timeout: 3)
        let stillOne = await writer.count
        XCTAssertEqual(stillOne, 1, "an unresolved worker retains its single slot")
        await writer.release()
        try await waitFor("worker idles after release") { journal.isIdleForTesting }
        XCTAssertTrue(journal.isIdleForTesting)
        let frames = await writer.frames
        XCTAssertEqual(frames, [[tab], [tab, tab]], "only the newest pending frame is written")
        let firstTake = await journal.take(), secondTake = await journal.take()
        XCTAssertEqual(firstTake, [])
        XCTAssertEqual(secondTake, [])
    }
    func testContinuationMarkerFollowsSessionAcrossTabsAndProjects() throws {
        let root = try root()
        defer { try? FileManager.default.removeItem(at: root) }
        let directory = root.appendingPathComponent("claims")
        XCTAssertTrue(LiveChatRelaunchFile.claimContinuation(tab, directory: directory))
        XCTAssertFalse(LiveChatRelaunchFile.claimContinuation(tab, directory: directory))
        let alias = LiveChatRelaunchPlan.Observed(project: "Harbor Alias", namespace: "Harbor Alias",
            agent: "codex", account: "default", sessionID: "owned-exact-session", live: true, midTurn: true, privacy: "standard")
        XCTAssertFalse(LiveChatRelaunchFile.claimContinuation(alias, directory: directory), "a different tab/project alias must not replay the same provider/account session")
        let next = LiveChatRelaunchPlan.Observed(project: "Harbor", namespace: "Harbor", agent: "codex",
            account: "default", sessionID: "different-owned-session", live: true, midTurn: true, privacy: "standard")
        XCTAssertTrue(LiveChatRelaunchFile.claimContinuation(next, directory: directory))
        let account = LiveChatRelaunchPlan.Observed(project: "Harbor", namespace: "Harbor", agent: "codex",
            account: "different-owned-account", sessionID: "owned-exact-session", live: true, midTurn: true, privacy: "standard")
        XCTAssertTrue(LiveChatRelaunchFile.claimContinuation(account, directory: directory))
    }

    func testEachQuitEpisodeIsContinuedOnceAndReplayIsRefused() throws {
        let root = try root()
        defer { try? FileManager.default.removeItem(at: root) }
        let directory = root.appendingPathComponent("claims")
        func episode(_ quit: TimeInterval) -> LiveChatRelaunchPlan.Observed {
            .init(project: "Harbor", namespace: "Harbor", agent: "codex", account: "default",
                sessionID: "long-lived-session", live: true, midTurn: true, privacy: "standard",
                quitAt: Date(timeIntervalSince1970: quit))
        }
        XCTAssertTrue(LiveChatRelaunchFile.claimContinuation(episode(1_800_000_000), directory: directory))
        XCTAssertFalse(LiveChatRelaunchFile.claimContinuation(episode(1_800_000_000), directory: directory),
            "the same quit episode replayed must stay refused")
        XCTAssertTrue(LiveChatRelaunchFile.claimContinuation(episode(1_800_100_000), directory: directory),
            "a later relaunch that interrupts the same session is a new episode")
    }

    func testCrashLoopIsCappedPerSessionPerHour() throws {
        let root = try root()
        defer { try? FileManager.default.removeItem(at: root) }
        let directory = root.appendingPathComponent("claims")
        var granted = 0
        for i in 0..<10 {
            let tab = LiveChatRelaunchPlan.Observed(project: "Harbor", namespace: "Harbor", agent: "codex",
                account: "default", sessionID: "loop-session", live: true, midTurn: true, privacy: "standard",
                quitAt: Date(timeIntervalSince1970: 1_800_000_000 + Double(i)))
            if LiveChatRelaunchFile.claimContinuation(tab, directory: directory) { granted += 1 }
        }
        XCTAssertEqual(granted, LiveChatRelaunchFile.maxContinuationsPerSessionPerHour)
    }

    func testUnstartedFrameSurvivesFreshJournalAndEmptyLiveSnapshot() async throws {
        let root = try root()
        defer { try? FileManager.default.removeItem(at: root) }
        let recordedAt = Date(timeIntervalSince1970: floor(Date().timeIntervalSince1970) - 3600)
        XCTAssertTrue(LiveChatRelaunchFile.write([tab], directory: root, now: recordedAt))
        let first = LiveChatRelaunchJournal(directory: root)
        let original = await first.take()
        XCTAssertEqual(original, [tab])
        first.submit([])
        try await waitFor("journal idles after empty snapshot") { first.isIdleForTesting }
        let second = await LiveChatRelaunchJournal(directory: root).take()
        XCTAssertEqual(second, [tab], "reading startup state must not burn unstarted tabs")
        let other = LiveChatRelaunchPlan.Observed(project: "Other", namespace: "Other", agent: "codex", account: "default",
            sessionID: "other-owned-session", live: true, midTurn: false, privacy: "standard")
        let beforeHello = LiveChatRelaunchPlan.Observed(project: tab.project, namespace: tab.namespace,
            agent: tab.agent, account: tab.account, sessionID: nil, live: true, midTurn: false, privacy: "standard")
        first.retain(beforeHello)
        first.submit([other])
        try await waitFor("journal idles after the other tab is submitted") { first.isIdleForTesting }
        let merged = LiveChatRelaunchFile.take(directory: root)
        XCTAssertEqual(merged?.count, 2)
        let saved = try JSONDecoder().decode(LiveChatRelaunchFile.Frame.self,
            from: Data(contentsOf: root.appendingPathComponent("previous-live.json")))
        XCTAssertEqual(saved.recordedAt, recordedAt, "unrelated live activity cannot renew old pending authority")
        XCTAssertTrue(merged?.contains(tab) == true, "unrelated live updates must not erase pending recovery")
        first.discard(project: tab.project, namespace: tab.namespace)
        try await waitFor("journal idles after discarding one tab") { first.isIdleForTesting }
        XCTAssertEqual(LiveChatRelaunchFile.take(directory: root), [other], "explicit disposition retires only its own tab")
        let fresh = try JSONDecoder().decode(LiveChatRelaunchFile.Frame.self,
            from: Data(contentsOf: root.appendingPathComponent("previous-live.json")))
        XCTAssertGreaterThan(fresh.recordedAt.timeIntervalSince(recordedAt), 3500)
        first.discardAll()
        try await waitFor("journal idles after discardAll") { first.isIdleForTesting }
        XCTAssertEqual(LiveChatRelaunchFile.take(directory: root), [])
    }
    private actor Counter {
        var count = 0
        var lastSize = 0
        func write(_ tabs: [LiveChatRelaunchPlan.Observed]) -> Bool { count += 1; lastSize = tabs.count; return true }
    }
    func testIdenticalSnapshotsDoNotRewriteSettledFrame() async throws {
        let root = try root()
        defer { try? FileManager.default.removeItem(at: root) }
        let counter = Counter()
        let journal = LiveChatRelaunchJournal(directory: root, reader: { [] }, writer: { await counter.write($0) })
        journal.submit([tab])
        try await waitFor("journal idles after the first submit") { journal.isIdleForTesting }
        journal.submit([tab])
        try await waitFor("journal idles after the repeat submit") { journal.isIdleForTesting }
        let writes = await counter.count
        XCTAssertEqual(writes, 1, "unchanged settled metadata must not generate filesystem work")
    }

    func testUnsafeReadIsExplainedAndCannotOverwriteUnknownState() async throws {
        let root = try root()
        defer { try? FileManager.default.removeItem(at: root) }
        let counter = Counter()
        var issues: [String] = []
        let journal = LiveChatRelaunchJournal(directory: root, reader: { nil },
            writer: { await counter.write($0) }, issue: { issues.append($0) })
        let frame = await journal.take()
        XCTAssertNil(frame)
        journal.submit([tab])
        try await waitFor("journal idles after the unsafe read") { journal.isIdleForTesting }
        XCTAssertTrue(journal.isIdleForTesting, "the count must be observed after asynchronous work quiesces")
        let count = await counter.count
        XCTAssertEqual(count, 0)
        XCTAssertTrue(issues.contains("startup_read_failed_state_preserved"))
    }

    func testRetentionCannotTurnAnAmbiguousFrameIntoUniqueAuthority() async throws {
        let root = try root()
        defer { try? FileManager.default.removeItem(at: root) }
        XCTAssertTrue(LiveChatRelaunchFile.write([tab, tab], directory: root))
        let journal = LiveChatRelaunchJournal(directory: root)
        let first = await journal.take()
        XCTAssertEqual(first?.count, 2)
        journal.submit([])
        try await waitFor("journal idles after retention") { journal.isIdleForTesting }
        XCTAssertEqual(LiveChatRelaunchFile.take(directory: root)?.count, 2,
            "retention cannot deduplicate conflicting observations into startup authority")
    }

    func testCapacityRefusalDoesNotPoisonAlreadyAdmittedRecords() async throws {
        let root = try root()
        defer { try? FileManager.default.removeItem(at: root) }
        let counter = Counter()
        var issues: [String] = []
        let journal = LiveChatRelaunchJournal(directory: root, reader: { [] },
            writer: { await counter.write($0) }, issue: { issues.append($0) })
        for i in 0..<129 {
            journal.retain(.init(project: "Harbor", namespace: "Harbor\u{1}\(i)", agent: "codex", account: "default",
                sessionID: "owned-\(i)", live: true, midTurn: false, privacy: "standard"))
        }
        try await waitFor("journal idles after the capacity refusal") { journal.isIdleForTesting }
        let size = await counter.lastSize
        XCTAssertEqual(size, 128, "a refused extra record must not prevent the admitted records being written")
        XCTAssertTrue(issues.contains("snapshot_capacity_refused"))
    }

    func testExpiredSafeFrameAllowsFreshSnapshots() async throws {
        let root = try root()
        defer { try? FileManager.default.removeItem(at: root) }
        XCTAssertTrue(LiveChatRelaunchFile.write([tab], directory: root, now: Date().addingTimeInterval(-8 * 24 * 3600)))
        let journal = LiveChatRelaunchJournal(directory: root)
        let expired = await journal.take()
        XCTAssertEqual(expired, [], "an expired valid frame is empty, not an unsafe read")
        journal.submit([tab])
        let finished = expectation(description: "fresh snapshot after expiry")
        journal.finishForQuit { ok in XCTAssertTrue(ok); finished.fulfill() }
        await fulfillment(of: [finished], timeout: 3)
        XCTAssertEqual(LiveChatRelaunchFile.take(directory: root), [tab], "expiry must not disable future persistence")
    }

}
