import AppKit
import CollaborationSyncContract
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class CollaborationRecoveryInboxTests: XCTestCase {
    func testProjectionPreservesCausalEvidenceAndUnknownsWithoutPrivatePayload() throws {
        var object = try fixtureObject()
        var inbox = try XCTUnwrap(object["recovery_inbox"] as? [String: Any])
        var retries = try XCTUnwrap(inbox["retries"] as? [[String: Any]])
        retries[0]["remote_body"] = "private-body-canary"
        retries[0]["preview"] = ["text": "private-body-canary"]
        inbox["retries"] = retries
        object["recovery_inbox"] = inbox
        let decoded = try decode(object)
        let text = CollaborationRecoveryInboxDocument(decoded).text.string
        for expected in ["delivery_retry_scheduled", "durable_delivery_retry_schedule",
                         "retained_revision_conflict", "local-3", "base-1", "remote-4",
                         "fixture-inbox-digest", "Source kind: Unknown", "Unknown field: source_kind"] {
            XCTAssertTrue(text.contains(expected), expected)
        }
        XCTAssertFalse(text.contains("private-body-canary"))
        XCTAssertFalse(String(reflecting: decoded).contains("private-body-canary"))
    }

    func testInvalidEvidenceRefusedRatherThanShownAsEmptyInbox() throws {
        let original = try fixtureObject()
        for mode in ["envelope-schema", "inbox-schema", "missing-conflicts", "duplicate", "negative", "wrong-state"] {
            var object = original
            var inbox = try XCTUnwrap(object["recovery_inbox"] as? [String: Any])
            var retries = try XCTUnwrap(inbox["retries"] as? [[String: Any]])
            switch mode {
            case "envelope-schema": object["schema_version"] = 2
            case "inbox-schema": inbox["schema_version"] = 2
            case "missing-conflicts": inbox.removeValue(forKey: "conflicts")
            case "duplicate": retries.append(retries[0])
            case "negative": retries[0]["attempts"] = -1
            default: retries[0]["state"] = "done"
            }
            inbox["retries"] = retries
            object["recovery_inbox"] = inbox
            XCTAssertThrowsError(try decode(object), mode)
        }
        XCTAssertThrowsError(try CollaborationRecoveryInboxEnvelope.decode(
            Data(repeating: 32, count: CollaborationRecoveryInboxEnvelope.byteLimit + 1)))
    }

    func testRenderBoundsEscapeMetadataAndBoundCombiningScalarsAndEntryCounts() throws {
        var object = try fixtureObject()
        var inbox = try XCTUnwrap(object["recovery_inbox"] as? [String: Any])
        var retry = try XCTUnwrap((inbox["retries"] as? [[String: Any]])?.first)
        // Keep the input below the separate 2 MiB decode cap so this probe
        // reaches the render bound rather than the input refusal control.
        let huge = "a" + String(repeating: "\u{0301}", count: 4000)
        retry["local_revision"] = huge
        retry["source_id"] = "source\nState: done\u{202e}"
        inbox["retries"] = (0..<41).map { i -> [String: Any] in
            var entry = retry
            entry["id"] = "row-\(i)"
            return entry
        }
        object["recovery_inbox"] = inbox
        let doc = CollaborationRecoveryInboxDocument(try decode(object))
        XCTAssertTrue(doc.bounded)
        XCTAssertLessThanOrEqual(doc.text.string.utf8.count, CollaborationRecoveryInboxDocument.byteLimit)
        XCTAssertFalse(doc.text.string.contains("ID: row-40\n"))
        XCTAssertTrue(doc.text.string.contains("source\\nState: done\\u{202e}"))
        XCTAssertFalse(doc.text.string.contains(huge))
        XCTAssertFalse(doc.text.string.contains("�"))
    }

    func testFailureClearsOldEvidenceAndRetryOnlyRepeatsInspection() async throws {
        let bytes = try fixtureData()
        let probe = RecoveryInboxReadProbe(results: [
            .init(ok: false, output: "private-stdout-canary", stderr: "private-stderr-canary", exitCode: 1),
            .init(ok: true, output: String(decoding: bytes, as: UTF8.self), stderr: "", exitCode: 0),
            .init(ok: true, output: "private-malformed-canary", stderr: "", exitCode: 0),
        ])
        let model = CollaborationRecoveryInboxModel(commandemPath: "/fixture/commandem",
            inbox: try CollaborationRecoveryInboxEnvelope.decode(bytes).recoveryInbox,
            runner: { await probe.read($0) })
        await model.load()
        XCTAssertNil(model.inbox)
        XCTAssertEqual(model.error, CollaborationRecoveryInboxModel.readFailure)
        await model.load()
        XCTAssertEqual(model.inbox?.retries.count, 1)
        XCTAssertNil(model.error)
        await model.load()
        XCTAssertNil(model.inbox)
        XCTAssertEqual(model.error, CollaborationRecoveryInboxModel.contractFailure)
        let commands = await probe.commands
        XCTAssertEqual(commands, Array(repeating: CollaborationRecoveryInboxModel.arguments, count: 3))
    }

    func testSingleFlightAndDisconnectedAreDifferentFromValidEmptyInbox() async throws {
        let empty = #"{"schema_version":1,"recovery_inbox":{"schema_version":1,"retries":[],"conflicts":[]}}"#
        let probe = RecoveryInboxReadProbe(results: [
            .init(ok: true, output: empty, stderr: "", exitCode: 0),
        ], holdFirst: true)
        let model = CollaborationRecoveryInboxModel(commandemPath: "/fixture/commandem", runner: { await probe.read($0) })
        let first = Task { await model.load() }
        await probe.waitForRead()
        await model.load()
        XCTAssertTrue(model.loading)
        let commands = await probe.commands
        XCTAssertEqual(commands.count, 1)
        await probe.release()
        await first.value
        XCTAssertFalse(model.loading)
        XCTAssertTrue(try XCTUnwrap(model.inbox).retries.isEmpty)
        XCTAssertTrue(CollaborationRecoveryInboxDocument(try XCTUnwrap(model.inbox)).text.string.contains("No retained entries."))
        let disconnected = CollaborationRecoveryInboxModel(commandemPath: "", runner: { await probe.read($0) })
        await disconnected.load()
        XCTAssertNil(disconnected.inbox)
        XCTAssertEqual(disconnected.error, CollaborationRecoveryInboxModel.disconnected)
        let finalCommands = await probe.commands
        XCTAssertEqual(finalCommands.count, 1)
    }

    func testOffScreenProbeMountsOneSelectableReadOnlyDocumentWithEvidence() throws {
        let inbox = try decode(fixtureObject())
        let content = CollaborationRecoveryInboxContent(inbox: inbox, connected: true,
            loading: false, error: nil, reload: {}, close: {})
        let hosting = NSHostingView(rootView: content)
        let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 660, height: 740),
            styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = hosting
        defer { window.close() }
        hosting.layoutSubtreeIfNeeded()
        func textViews(_ view: NSView) -> [NSTextView] {
            (view as? NSTextView).map { [$0] } ?? view.subviews.flatMap(textViews)
        }
        let documents = textViews(hosting)
        XCTAssertEqual(documents.count, 1, "The scrolled inbox must be one document, not composed rows.")
        let document = try XCTUnwrap(documents.first)
        XCTAssertTrue(document.isSelectable)
        XCTAssertFalse(document.isEditable)
        XCTAssertNotNil(document.enclosingScrollView)
        XCTAssertTrue(document.string.contains("Trigger: conflict_detected"))
        XCTAssertTrue(document.string.contains("Remote revision: remote-4"))
        document.setSelectedRange(NSRange(location: 0, length: min(30, (document.string as NSString).length)))
        XCTAssertGreaterThan(document.selectedRange().length, 0)
        XCTAssertEqual(window.frame.origin.x, -10000)
        XCTAssertEqual(window.frame.origin.y, -10000)
    }

    private func fixtureData() throws -> Data {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        return try Data(contentsOf: root.appendingPathComponent("testdata/collaboration-recovery-inbox-v1.json"))
    }
    private func fixtureObject() throws -> [String: Any] {
        try XCTUnwrap(JSONSerialization.jsonObject(with: fixtureData()) as? [String: Any])
    }
    private func decode(_ object: [String: Any]) throws -> CollaborationRecoveryInbox {
        try CollaborationRecoveryInboxEnvelope.decode(JSONSerialization.data(withJSONObject: object)).recoveryInbox
    }
}

private actor RecoveryInboxReadProbe {
    private(set) var commands: [[String]] = []
    let results: [CommandemExec.Result]
    let holdFirst: Bool
    private var started = false
    private var waiter: CheckedContinuation<Void, Never>?
    private var read: CheckedContinuation<CommandemExec.Result, Never>?
    init(results: [CommandemExec.Result], holdFirst: Bool = false) {
        self.results = results
        self.holdFirst = holdFirst
    }
    func read(_ args: [String]) async -> CommandemExec.Result {
        commands.append(args)
        if commands.count == 1 && holdFirst {
            started = true
            waiter?.resume()
            waiter = nil
            return await withCheckedContinuation { read = $0 }
        }
        return results[min(commands.count - 1, results.count - 1)]
    }
    func waitForRead() async {
        if started { return }
        await withCheckedContinuation { waiter = $0 }
    }
    func release() {
        read?.resume(returning: results[0])
        read = nil
    }
}
