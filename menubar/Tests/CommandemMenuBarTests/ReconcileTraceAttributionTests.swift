import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ReconcileTraceAttributionTests: XCTestCase {
    private func withPrivateFixture(_ body: (CommandemChat, CommandemChat) throws -> Void) throws {
        guard !ChatTrace.enabled, TestPrefsOverride.active == nil else {
            return XCTFail("RECONCILE_TRACE_INVALID: private XCTest defaults required")
        }
        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent("reconcile-trace-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        let suite = "reconcile-trace-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let prior = TestPrefsOverride.active, journal = InteractionEventJournal.pathOverride
        InteractionEventJournal.flushForTesting()
        TestPrefsOverride.active = defaults
        InteractionEventJournal.pathOverride = root.appendingPathComponent("interaction.jsonl")
        defaults.set(false, forKey: "commandem.chatSmartReplies")
        let first = CommandemChat(), second = CommandemChat()
        defer {
            first.stop(); second.stop()
            InteractionEventJournal.flushForTesting()
            InteractionEventJournal.pathOverride = journal
            TestPrefsOverride.active = prior
            defaults.removePersistentDomain(forName: suite)
            do { try FileManager.default.removeItem(at: root) }
            catch { XCTFail("RECONCILE_TRACE_INVALID: private fixture cleanup failed") }
        }
        for (index, chat) in [first, second].enumerated() {
            chat.registryProject = "ReconcileProject"
            chat.registryPreferenceKey = "ReconcileProject-test-pane-\(index)"
            chat.setLastStartArgsForTesting(project: "ReconcileProject", agent: "codex")
            chat.setSessionIDForTesting("reconcile-test-session-\(index)-" + UUID().uuidString)
            XCTAssertFalse(chat.isRunning, "RECONCILE_TRACE_INVALID: no process may start")
        }
        try body(first, second)
    }

    private func ready(_ chat: CommandemChat) {
        chat.handle(Data(#"{"event":"ready"}"#.utf8))
    }

    func testEmptyReadyTraceIdentifiesOnlyEmptyPaneInSameProject() throws {
        try withPrivateFixture { kept, empty in
            kept.messages = [.init(role: "assistant", text: "owned fixture row")]
            kept.setPreloadedSIDForTesting(kept.sessionID)
            var keptLines: [String] = [], emptyLines: [String] = []
            kept.reconcileTraceForTesting = { keptLines.append($0) }
            empty.reconcileTraceForTesting = { emptyLines.append($0) }
            ready(kept); ready(empty)
            XCTAssertEqual(kept.messages.count, 1)
            XCTAssertTrue(empty.messages.isEmpty)
            XCTAssertTrue(keptLines.isEmpty)
            XCTAssertEqual(emptyLines.count, 1, "RECONCILE_TRACE_INVALID: actual ready path not observed")
            let line = try XCTUnwrap(emptyLines.first)
            let session = try XCTUnwrap(empty.sessionID)
            let required = ["namespace=" + empty.registryPreferenceKey.debugDescription,
                "pane=" + empty.announceLaneID.debugDescription, "provider=codex",
                "session=" + session.debugDescription,
                "generation=\(empty.generation)", "before=0", "replay=0", "after=0",
                "classification=legitimate_empty", "refusal=none"]
            XCTAssertTrue(required.allSatisfy { line.contains($0) },
                          "RECONCILE_TRACE_MISSING_ATTRIBUTION: empty pane must identify its actual owner and counts")
            XCTAssertFalse(line.contains("owned fixture row"))
        }
    }

    func testTwoEmptySameProjectPanesHaveDistinctAttributedRecords() throws {
        try withPrivateFixture { first, second in
            var firstLines: [String] = [], secondLines: [String] = []
            first.reconcileTraceForTesting = { firstLines.append($0) }
            second.reconcileTraceForTesting = { secondLines.append($0) }
            ready(first); ready(second)
            XCTAssertTrue(first.messages.isEmpty && second.messages.isEmpty)
            XCTAssertEqual(firstLines.count, 1, "RECONCILE_TRACE_INVALID: first actual ready not observed")
            XCTAssertEqual(secondLines.count, 1, "RECONCILE_TRACE_INVALID: second actual ready not observed")
            let a = try XCTUnwrap(firstLines.first), b = try XCTUnwrap(secondLines.first)
            XCTAssertTrue(a != b && a.contains(first.registryPreferenceKey.debugDescription)
                && b.contains(second.registryPreferenceKey.debugDescription),
                "RECONCILE_TRACE_PANES_COLLIDE: same project cannot erase pane attribution")
        }
    }

    func testNonemptyReadyKeepsRowsWithoutAnEmptyDiagnostic() throws {
        try withPrivateFixture { chat, _ in
            chat.messages = [.init(role: "assistant", text: "owned healthy row")]
            chat.setPreloadedSIDForTesting(chat.sessionID)
            var lines: [String] = []
            chat.reconcileTraceForTesting = { lines.append($0) }
            ready(chat)
            XCTAssertEqual(chat.messages.map(\.text), ["owned healthy row"])
            XCTAssertTrue(lines.isEmpty)
            XCTAssertFalse(chat.isRunning)
        }
    }
    func testRefusedMetadataReplayIsNotClassifiedAsLegitimatelyEmpty() throws {
        try withPrivateFixture { chat, _ in
            let session = try XCTUnwrap(chat.sessionID)
            chat.testPrepareForStart(resume: session, fork: false, project: "ReconcileProject")
            chat.setSessionIDForTesting(session)
            let hello: [String: Any] = ["event": "hello", "provider": "codex", "account": "default",
                "project": "ReconcileProject", "resumed": session, "incognito": false]
            chat.handle(try JSONSerialization.data(withJSONObject: hello))
            var lines: [String] = []
            chat.reconcileTraceForTesting = { lines.append($0) }
            ready(chat)
            XCTAssertTrue(chat.messages.isEmpty)
            XCTAssertNotNil(chat.savedHistoryFailure, "RECONCILE_TRACE_INVALID: metadata refusal not delivered")
            XCTAssertEqual(lines.count, 1)
            let line = try XCTUnwrap(lines.first)
            XCTAssertTrue(line.contains("refusal=metadata") && line.contains("classification=refused_empty"))
            XCTAssertFalse(line.contains("classification=legitimate_empty"))
        }
    }

    func testCountClassificationDoesNotCallDroppedRowsLegitimatelyEmpty() {
        let displayed = CommandemChat.emptyReconcileTraceForTesting(before: 2, replay: 0, refusal: "metadata")
        XCTAssertTrue(displayed.contains("classification=had_messages_now_empty"))
        let buffered = CommandemChat.emptyReconcileTraceForTesting(before: 0, replay: 2)
        XCTAssertTrue(buffered.contains("classification=had_replay_now_empty"))
        let refused = CommandemChat.emptyReconcileTraceForTesting(before: 0, replay: 0, refusal: "scope")
        XCTAssertTrue(refused.contains("classification=refused_empty"))
        let empty = CommandemChat.emptyReconcileTraceForTesting(before: 0, replay: 0)
        XCTAssertTrue(empty.contains("classification=legitimate_empty"))
    }

    func testOpaqueBindingsStayOnOneContentFreeDiagnosticLine() {
        let line = CommandemChat.emptyReconcileTraceForTesting(namespace: "fixture\npane\"",
            session: "fixture\nsession\"", before: 0, replay: 0)
        XCTAssertFalse(line.contains("\n"))
        XCTAssertTrue(line.contains("namespace=" + "fixture\npane\"".debugDescription))
        XCTAssertTrue(line.contains("session=" + "fixture\nsession\"".debugDescription))
        XCTAssertFalse(line.contains("text="))
        XCTAssertFalse(line.contains("account="))
    }

}
