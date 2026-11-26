import Foundation
import XCTest
@testable import CommandemMenuBar

/// Production CommandemChat busy observers and NDJSON handle(_:) are the
/// treatment. Only process registration and durable storage are injected.
/// No start(), process, provider, app window, owner ledger, or defaults write
/// participates. Session setters exercise the production session observer
/// without the unrelated preference updates in handle(session).
@MainActor
final class ChatLaneLedgerChatTests: XCTestCase {
    private typealias Entry = ChatProcessLedger.Entry
    private typealias Binding = ChatProcessLedger.Binding
    private let end = Date(timeIntervalSince1970: 1_792_068_000)

    private final class Fixture {
        let root: URL
        let path: URL
        let queue = DispatchQueue(label: "commandem.private-chat-lane-control")
        let unrelated = Entry(pid: 9001, lstart: "fixture-unrelated-birth",
                              project: "unrelated-fixture-project", agent: "claude",
                              ownerPid: 9002, ownerLstart: "fixture-unrelated-owner",
                              preferenceKey: "unrelated-fixture-tab")
        private let lock = NSLock()
        private var writes = 0
        private var callbackMain: [(String, Bool)] = []

        init() throws {
            root = FileManager.default.temporaryDirectory
                .appendingPathComponent("chat-lane-chat-\(UUID().uuidString)", isDirectory: true)
            path = root.appendingPathComponent("chat_processes.json")
            try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
            try JSONEncoder().encode([unrelated]).write(to: path, options: .atomic)
        }

        deinit { try? FileManager.default.removeItem(at: root) }

        private func callback(_ kind: String) {
            lock.lock(); defer { lock.unlock() }
            callbackMain.append((kind, Thread.isMainThread))
        }

        func binding(pid: Int32 = 4242,
                     address: String = "codex@00000000-0000-4000-8000-000000000001") -> Binding {
            Binding(pid: pid, project: "fixture-project", agent: "codex",
                    preferenceKey: "fixture-project\u{1}fixture-tab", address: address,
                    ownerPID: 8080, queue: queue,
                    birthLookup: { [self] pid in
                        callback("birth")
                        return pid == 8080 ? "fixture-owner-birth" : "fixture-proxy-birth"
                    },
                    read: { [self] in
                        callback("read")
                        return try? JSONDecoder().decode([Entry].self, from: Data(contentsOf: path))
                    },
                    write: { [self] rows in
                        callback("write")
                        do {
                            try JSONEncoder().encode(rows).write(to: path, options: .atomic)
                            lock.lock(); writes += 1; lock.unlock()
                            return true
                        } catch { return false }
                    })
        }

        var writeCount: Int {
            lock.lock(); defer { lock.unlock() }
            return writes
        }

        func resetWriteCount() {
            lock.lock(); defer { lock.unlock() }
            writes = 0
        }

        func rows() throws -> [Entry] {
            try JSONDecoder().decode([Entry].self, from: Data(contentsOf: path))
        }

        func wire(pid: Int32 = 4242) throws -> [String: Any] {
            let rows = try XCTUnwrap(JSONSerialization.jsonObject(
                with: Data(contentsOf: path)) as? [[String: Any]])
            return try XCTUnwrap(rows.first { ($0["pid"] as? NSNumber)?.int32Value == pid })
        }

        func assertIsolatedCallbacks(file: StaticString = #filePath, line: UInt = #line) throws {
            lock.lock()
            let sampled = callbackMain
            lock.unlock()
            XCTAssertTrue(sampled.contains { $0.0 == "birth" }, file: file, line: line)
            XCTAssertTrue(sampled.contains { $0.0 == "read" }, file: file, line: line)
            XCTAssertTrue(sampled.contains { $0.0 == "write" }, file: file, line: line)
            XCTAssertFalse(sampled.contains { $0.1 },
                           "all injected birth/read/write callbacks must execute off main",
                           file: file, line: line)
            XCTAssertEqual(try rows().first { $0.pid == unrelated.pid }, unrelated,
                           "transition RMW must preserve unrelated rows", file: file, line: line)
        }
    }

    private func drain(_ binding: Binding, file: StaticString = #filePath, line: UInt = #line) {
        let completed = expectation(description: "private ledger queue drained")
        binding.drainForTesting { completed.fulfill() }
        wait(for: [completed], timeout: 10)
    }

    private func handle(_ chat: CommandemChat, _ json: String) {
        chat.handle(Data(json.utf8))
    }

    private func attached(_ fixture: Fixture, ephemeral: Bool = false) -> (CommandemChat, Binding) {
        let chat = CommandemChat()
        let binding = fixture.binding()
        chat.attachLaneLedgerForTesting(binding, ephemeral: ephemeral, now: { self.end })
        drain(binding)
        fixture.resetWriteCount()
        return (chat, binding)
    }

    private func close(_ binding: Binding) {
        binding.close()
        drain(binding)
    }

    private func assertGenericPreview(_ fixture: Fixture,
                                      excludes: [String],
                                      file: StaticString = #filePath,
                                      line: UInt = #line) throws {
        let row = try fixture.wire()
        let preview = try XCTUnwrap(row["preview"] as? String, file: file, line: line)
        XCTAssertLessThanOrEqual(preview.count, 120, file: file, line: line)
        XCTAssertFalse(preview.unicodeScalars.contains { CharacterSet.controlCharacters.contains($0) },
                       "the preview must be one bounded state description", file: file, line: line)
        let raw = try String(contentsOf: fixture.path, encoding: .utf8)
        for text in excludes {
            XCTAssertFalse(raw.contains(text), "ledger must not contain transcript or tool text",
                           file: file, line: line)
        }
    }

    func testFreshCodexReadyAndHistoryStayUnknownUntilObservedTurn() throws {
        let fixture = try Fixture()
        let (chat, binding) = attached(fixture)
        defer { close(binding) }
        chat.setLastStartArgsForTesting(agent: "codex")
        handle(chat, #"{"event":"hello","agent":"codex"}"#)
        chat.setSessionIDForTesting("fixture-resumed-session")
        handle(chat, #"{"event":"message","role":"assistant","text":"Historical answer","historical":true}"#)
        handle(chat, #"{"event":"ready"}"#)
        drain(binding)
        XCTAssertFalse(chat.busy)
        XCTAssertNil(try fixture.wire()["state"], "ready/history do not prove an observed turn")
        XCTAssertNil(try fixture.wire()["last_turn_end"])
        XCTAssertEqual(try fixture.wire()["session_id"] as? String, "fixture-resumed-session")
        fixture.resetWriteCount()
        chat.busy = true
        drain(binding)
        XCTAssertEqual(try fixture.wire()["state"] as? String, "busy")
        handle(chat, #"{"event":"result"}"#)
        drain(binding)
        XCTAssertEqual(try fixture.wire()["state"] as? String, "idle")
        XCTAssertNotNil(try fixture.wire()["last_turn_end"])
        XCTAssertEqual(fixture.writeCount, 2)
        try fixture.assertIsolatedCallbacks()
    }

    func testBusyTurnPersistsEachNewSessionOnceBeforeResult() throws {
        let fixture = try Fixture()
        let (chat, binding) = attached(fixture)
        defer { close(binding) }
        chat.busy = true
        drain(binding)
        XCTAssertEqual(try fixture.wire()["state"] as? String, "busy")
        fixture.resetWriteCount()
        chat.setSessionIDForTesting("s1")
        drain(binding)
        XCTAssertEqual(try fixture.wire()["session_id"] as? String, "s1",
                       "the asking tool needs the session before the first turn ends")
        chat.setSessionIDForTesting("s1")
        for _ in 0..<96 {
            chat.busy = true
            handle(chat, #"{"event":"delta","text":"PRIVATE_STREAM_TEXT "}"#)
        }
        drain(binding)
        XCTAssertTrue(chat.busy)
        XCTAssertEqual(fixture.writeCount, 1, "duplicate session events and stream ticks do not write")
        chat.setSessionIDForTesting("s2")
        drain(binding)
        chat.setSessionIDForTesting("s2")
        chat.busy = true
        drain(binding)
        XCTAssertTrue(chat.busy)
        XCTAssertEqual(try fixture.wire()["session_id"] as? String, "s2")
        XCTAssertEqual(fixture.writeCount, 2, "a replacement session adds one write")
        handle(chat, #"{"event":"result","ts":"2026-10-15T13:20:00Z"}"#)
        drain(binding)
        let row = try fixture.wire()
        XCTAssertFalse(chat.busy)
        XCTAssertTrue(chat.messages.last?.text.contains("PRIVATE_STREAM_TEXT") == true,
                      "the real delta/result path must actually receive and settle the treatment")
        XCTAssertEqual(row["state"] as? String, "idle")
        XCTAssertEqual(row["session_id"] as? String, "s2")
        let timestamp = try XCTUnwrap(row["last_turn_end"] as? String)
        XCTAssertEqual(ISO8601DateFormatter().date(from: timestamp), end)
        XCTAssertEqual(fixture.writeCount, 3, "the turn end adds one state write")
        try assertGenericPreview(fixture, excludes: ["PRIVATE_STREAM_TEXT"])
        try fixture.assertIsolatedCallbacks()
    }

    func testDuplicateAssignmentsAndDeltasDoNotWrite() throws {
        let fixture = try Fixture()
        let (chat, binding) = attached(fixture)
        defer { close(binding) }
        chat.busy = true
        drain(binding)
        chat.setSessionIDForTesting("fixture-pending-session")
        drain(binding)
        fixture.resetWriteCount()
        for _ in 0..<64 {
            chat.busy = true
            chat.pendingConfirm = nil
            chat.pendingPlan = nil
            chat.setSessionIDForTesting("fixture-pending-session")
            handle(chat, #"{"event":"delta","text":"fixture-delta"}"#)
        }
        drain(binding)
        XCTAssertEqual(fixture.writeCount, 0)
        XCTAssertEqual(try fixture.wire()["state"] as? String, "busy")
        try fixture.assertIsolatedCallbacks()
    }

    func testToolApprovalResolvesToBusyAndHistoricalApprovalDoesNotWrite() throws {
        let fixture = try Fixture()
        let (chat, binding) = attached(fixture)
        defer { close(binding) }
        chat.busy = true
        drain(binding)
        fixture.resetWriteCount()
        handle(chat, #"{"event":"confirm","confirm_id":"history","historical":true,"tool":"Bash","tool_input":"PRIVATE_TOOL_ARGUMENT"}"#)
        drain(binding)
        XCTAssertEqual(fixture.writeCount, 0)
        handle(chat, #"{"event":"confirm","confirm_id":"live","tool":"Bash","tool_input":"PRIVATE_TOOL_ARGUMENT"}"#)
        drain(binding)
        XCTAssertEqual(try fixture.wire()["state"] as? String, "awaiting-approval")
        XCTAssertEqual(fixture.writeCount, 1)
        handle(chat, #"{"event":"confirm","confirm_id":"live","tool":"Bash","tool_input":"PRIVATE_TOOL_ARGUMENT"}"#)
        handle(chat, #"{"event":"confirm_resolved","confirm_id":"different"}"#)
        drain(binding)
        XCTAssertEqual(fixture.writeCount, 1)
        handle(chat, #"{"event":"confirm_resolved","confirm_id":"live"}"#)
        drain(binding)
        XCTAssertEqual(try fixture.wire()["state"] as? String, "busy")
        XCTAssertEqual(fixture.writeCount, 2)
        try assertGenericPreview(fixture, excludes: ["PRIVATE_TOOL_ARGUMENT"])
        try fixture.assertIsolatedCallbacks()
    }

    func testPlanWaitSurvivesResultAndClearsToIdle() throws {
        let fixture = try Fixture()
        let (chat, binding) = attached(fixture)
        defer { close(binding) }
        chat.busy = true
        drain(binding)
        handle(chat, #"{"event":"plan","text":"PRIVATE_PLAN_TEXT"}"#)
        drain(binding)
        XCTAssertEqual(try fixture.wire()["state"] as? String, "awaiting-approval")
        handle(chat, #"{"event":"result"}"#)
        drain(binding)
        let waiting = try fixture.wire()
        XCTAssertFalse(chat.busy)
        XCTAssertNotNil(chat.pendingPlan)
        XCTAssertEqual(waiting["state"] as? String, "awaiting-approval")
        XCTAssertNotNil(waiting["last_turn_end"] as? String)
        chat.pendingPlan = nil
        drain(binding)
        XCTAssertEqual(try fixture.wire()["state"] as? String, "idle")
        try assertGenericPreview(fixture, excludes: ["PRIVATE_PLAN_TEXT"])
        try fixture.assertIsolatedCallbacks()
    }

    func testApprovalWithoutObservedTurnResolvesToUnknownWithoutInventingTurnEnd() throws {
        let fixture = try Fixture()
        let (chat, binding) = attached(fixture)
        defer { close(binding) }
        handle(chat, #"{"event":"confirm","confirm_id":"idle-confirm","tool":"Read"}"#)
        drain(binding)
        XCTAssertEqual(try fixture.wire()["state"] as? String, "awaiting-approval")
        handle(chat, #"{"event":"confirm_resolved","confirm_id":"idle-confirm"}"#)
        drain(binding)
        let row = try fixture.wire()
        XCTAssertNil(row["state"], "an approval without an observed turn cannot establish idle")
        XCTAssertNil(row["last_turn_end"], "an approval without a busy edge is not a completed turn")
        try fixture.assertIsolatedCallbacks()
    }

    func testIdleSessionChangesPublishOnceAndFreshBindingCannotInheritSession() throws {
        let fixture = try Fixture()
        let (chat, oldBinding) = attached(fixture)
        chat.setSessionIDForTesting("fixture-session-a")
        drain(oldBinding)
        XCTAssertEqual(try fixture.wire()["session_id"] as? String, "fixture-session-a")
        XCTAssertEqual(fixture.writeCount, 1)
        chat.setSessionIDForTesting("fixture-session-a")
        drain(oldBinding)
        XCTAssertEqual(fixture.writeCount, 1)
        chat.setSessionIDForTesting("fixture-session-b")
        drain(oldBinding)
        XCTAssertEqual(fixture.writeCount, 2)
        let replacement = fixture.binding(pid: 4243,
            address: "codex@00000000-0000-4000-8000-000000000002")
        chat.attachLaneLedgerForTesting(replacement, now: { self.end })
        drain(replacement)
        XCTAssertNil(try fixture.wire(pid: 4243)["session_id"],
                     "a new process binding starts without an observed provider session")
        chat.setSessionIDForTesting("fixture-session-b")
        drain(replacement)
        XCTAssertEqual(try fixture.wire(pid: 4243)["session_id"] as? String, "fixture-session-b")
        try fixture.assertIsolatedCallbacks()
        close(replacement)
        close(oldBinding)
    }

    func testIncognitoAndStrictBindingsNeverPersistSessionOrTranscript() throws {
        for privacy in [PrivacyMode.incognito, .strict] {
            let fixture = try Fixture()
            let chat = CommandemChat()
            chat.setLastStartArgsForTesting(privacyMode: privacy)
            let binding = fixture.binding()
            chat.attachLaneLedgerForTesting(binding, ephemeral: true, now: { self.end })
            drain(binding)
            chat.busy = true
            chat.setSessionIDForTesting("PRIVATE_EPHEMERAL_SESSION")
            handle(chat, #"{"event":"delta","text":"PRIVATE_EPHEMERAL_TRANSCRIPT"}"#)
            handle(chat, #"{"event":"result"}"#)
            drain(binding)
            let row = try fixture.wire()
            XCTAssertEqual(row["state"] as? String, "idle")
            XCTAssertNil(row["session_id"], "\(privacy.rawValue) must not persist the provider ID")
            try assertGenericPreview(fixture,
                excludes: ["PRIVATE_EPHEMERAL_SESSION", "PRIVATE_EPHEMERAL_TRANSCRIPT"])
            try fixture.assertIsolatedCallbacks()
            close(binding)
        }
    }

    func testLateIncognitoHelloPurgesPreviouslyObservedSession() throws {
        let fixture = try Fixture()
        let (chat, binding) = attached(fixture)
        defer { close(binding) }
        chat.setSessionIDForTesting("PRIVATE_PRE_HELLO_SESSION")
        drain(binding)
        XCTAssertEqual(try fixture.wire()["session_id"] as? String, "PRIVATE_PRE_HELLO_SESSION")
        handle(chat, #"{"event":"hello","incognito":true}"#)
        drain(binding)
        XCTAssertTrue(chat.incognitoActive)
        XCTAssertNil(try fixture.wire()["session_id"])
        try assertGenericPreview(fixture, excludes: ["PRIVATE_PRE_HELLO_SESSION"])
        try fixture.assertIsolatedCallbacks()
    }

    func testQueuedStopBeforeRegisterCannotResurrectRemovedRow() throws {
        let fixture = try Fixture()
        fixture.queue.suspend()
        let binding = fixture.binding()
        let chat = CommandemChat()
        chat.attachLaneLedgerForTesting(binding, now: { self.end })
        chat.busy = true
        handle(chat, #"{"event":"confirm","confirm_id":"queued-confirm","tool":"Read"}"#)
        // No session or transcript is assigned: real stop's unrelated
        // transcript-cache branch therefore remains unreachable.
        chat.stop()
        fixture.queue.resume()
        drain(binding)
        XCTAssertFalse(chat.busy)
        XCTAssertNil(chat.pendingConfirm)
        XCTAssertEqual(try fixture.rows(), [fixture.unrelated])
    }

    func testQueuedOldUpdatesCannotOverwriteChatReplacementAtSamePID() throws {
        let fixture = try Fixture()
        let (chat, oldBinding) = attached(fixture)
        fixture.queue.suspend()
        chat.busy = true
        chat.stop()
        let replacement = fixture.binding(
            address: "codex@00000000-0000-4000-8000-000000000003")
        chat.attachLaneLedgerForTesting(replacement, now: { self.end })
        chat.setSessionIDForTesting("fixture-replacement-session")
        fixture.queue.resume()
        drain(replacement)
        let row = try fixture.wire()
        XCTAssertEqual(row["address"] as? String,
                       "codex@00000000-0000-4000-8000-000000000003")
        XCTAssertEqual(row["session_id"] as? String, "fixture-replacement-session")
        XCTAssertNil(row["last_turn_end"], "the cancelled process's busy-clear must not stamp its replacement")
        try fixture.assertIsolatedCallbacks()
        close(oldBinding)
        XCTAssertEqual(try fixture.wire()["session_id"] as? String, "fixture-replacement-session")
        close(replacement)
    }
}
